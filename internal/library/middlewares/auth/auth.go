package auth

import (
	"context"
	"fmt"
	"net/http"
	"os"

	"github.com/faisalhardin/medilink/internal/config"
	roleconst "github.com/faisalhardin/medilink/internal/entity/constant/role"
	"github.com/faisalhardin/medilink/internal/entity/model"
	authuc "github.com/faisalhardin/medilink/internal/entity/usecase/auth"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	commonwriter "github.com/faisalhardin/medilink/internal/library/common/writer"
	"github.com/faisalhardin/medilink/internal/library/util/common/binding"
	authusecase "github.com/faisalhardin/medilink/internal/usecase/auth"
	"github.com/go-chi/cors"
)

const (
	ContentLength         = "Content-Length"
	ContentType           = "Content-Type"
	Authorization         = "Authorization"
	AccountsAuthorization = "accounts-authorization"
	Bearer                = "Bearer %s"
	Key                   = "key=%s"
	Basic                 = "Basic %s"
	XAppKey               = "X-App-Key"
)

var AllowedHeaders = []string{
	"Accept",
	ContentType,
	ContentLength,
	"Authorization",
	"Accept-Encoding",
	"accounts-authorization",
	"X-CSRF-Token",
	"API-KEY",
	"X-Device",
	"X-Element-ID",
	"x-requested-with",
	"Idempotency-Key",
	XAppKey,
}

var AllowedMethodRequest = []string{
	"OPTIONS",
	"GET",
	"POST",
	"PUT",
	"DELETE",
	"PATCH",
}

type PermissionChecker interface {
	HasStaffPermission(ctx context.Context, staffID, clinicID int64, code string) (bool, error)
}

type Module struct {
	Cfg         *config.Config
	AuthUC      authuc.AuthUC
	Permissions PermissionChecker
}

type userAuth struct{}

var (
	userContextKey = userAuth{}
)

func NewMiddlewareModule(module *Module) *Module {
	return module
}

func (m *Module) AuthHandler(next http.Handler) http.Handler {

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		bearerToken := r.Header.Get("Authorization")
		token, err := authusecase.GetBearerToken(bearerToken)
		if err != nil {
			handleError(ctx, w, r, err)
			return
		}

		userDetail, err := m.AuthUC.HandleAuthMiddleware(ctx, token)
		if err != nil {
			handleError(ctx, w, r, err)
			return
		}

		ctx = SetUserDetailToCtx(ctx, userDetail)
		r = r.WithContext(ctx)
		next.ServeHTTP(w, r)

	})
}

func (m *Module) RequirePermission(requiredPermission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			userDetail, found := GetUserDetailFromCtx(ctx)
			if !found {
				handleError(ctx, w, r, commonerr.SetNewUnauthorizedAPICall())
				return
			}

			userDetail.EnsureAuthSets()
			if userDetail.RolesIDSet[roleconst.Administrator] {
				next.ServeHTTP(w, r)
				return
			}

			if !userDetail.PermissionsSet[requiredPermission] {
				handleError(ctx, w, r, commonerr.SetNewError(
					http.StatusForbidden,
					"insufficient_permissions",
					fmt.Sprintf("User does not have required permission: %s", requiredPermission),
				))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// RequireAdministrator admits only the administrator role. No permission code grants access.
func (m *Module) RequireAdministrator(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		userDetail, found := GetUserDetailFromCtx(ctx)
		if !found {
			handleError(ctx, w, r, commonerr.SetNewUnauthorizedAPICall())
			return
		}

		userDetail.EnsureAuthSets()
		if !userDetail.RolesIDSet[roleconst.Administrator] {
			handleError(ctx, w, r, commonerr.SetNewError(
				http.StatusForbidden,
				"insufficient_permissions",
				"User does not have the administrator role",
			))
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (m *Module) RequireAnyPermission(permissions ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			userDetail, found := GetUserDetailFromCtx(ctx)
			if !found {
				handleError(ctx, w, r, commonerr.SetNewUnauthorizedAPICall())
				return
			}

			userDetail.EnsureAuthSets()
			if userDetail.RolesIDSet[roleconst.Administrator] {
				next.ServeHTTP(w, r)
				return
			}

			for _, perm := range permissions {
				if userDetail.PermissionsSet[perm] {
					next.ServeHTTP(w, r)
					return
				}
			}

			handleError(ctx, w, r, commonerr.SetNewError(
				http.StatusForbidden,
				"insufficient_permissions",
				"User does not have any of the required permissions",
			))
		})
	}
}

func (m *Module) RequirePermissionStrict(code string) func(http.Handler) http.Handler {
	return m.RequirePermissionStrictWhen(code, func(*http.Request) bool { return true })
}

func (m *Module) RequirePermissionStrictWhen(code string, applies func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			userDetail, found := GetUserDetailFromCtx(ctx)
			if !found {
				handleError(ctx, w, r, commonerr.SetNewUnauthorizedAPICall())
				return
			}
			if applies != nil && !applies(r) {
				next.ServeHTTP(w, r)
				return
			}
			if m.Permissions == nil {
				handleError(ctx, w, r, commonerr.SetNewInternalError())
				return
			}

			granted, err := m.Permissions.HasStaffPermission(ctx, userDetail.UserID, userDetail.InstitutionID, code)
			if err != nil {
				handleError(ctx, w, r, err)
				return
			}
			if !granted {
				handleError(ctx, w, r, commonerr.SetNewError(
					http.StatusForbidden,
					"insufficient_permissions",
					fmt.Sprintf("User does not have required permission: %s", code),
				))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

type archivedListQuery struct {
	IncludeArchived bool `schema:"include_archived"`
}

func WantsArchivedServicePointList(r *http.Request) bool {
	var q archivedListQuery
	if err := binding.Bind(r, &q); err != nil {
		return true
	}
	return q.IncludeArchived
}

func (m *Module) CorsHandler(next http.Handler) http.Handler {
	allowedOrigins := []string{m.Cfg.WebConfig.Host}
	c := cors.New(cors.Options{
		AllowedOrigins:   allowedOrigins,
		AllowedMethods:   AllowedMethodRequest,
		AllowedHeaders:   AllowedHeaders,
		AllowCredentials: true,
		ExposedHeaders:   []string{"Cross-Origin-Opener-Policy", "X-Redirect-To"},
		Debug:            os.Getenv("ENVIRONMENT") == "development",
	})

	return c.Handler(next)
}

func SetUserDetailToCtx(ctx context.Context, data model.UserJWTPayload) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, userContextKey, data)
}

func GetUserDetailFromCtx(ctx context.Context) (model.UserJWTPayload, bool) {
	user, ok := ctx.Value(userContextKey).(model.UserJWTPayload)
	return user, ok
}

func handleError(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) {
	commonwriter.SetError(ctx, w, err)
}
