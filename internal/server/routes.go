package server

import (
	"encoding/json"
	"log"
	"net/http"

	permconst "github.com/faisalhardin/medilink/internal/entity/constant/permission"
	utilhandler "github.com/faisalhardin/medilink/internal/library/util/handler"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/markbates/goth/gothic"
)

func RegisterRoutes(m *module) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(utilhandler.Handler)
	r.Use(m.middlewareModule.CorsHandler)
	r.Route("/v1", func(v1 chi.Router) {
		v1.Group(func(authed chi.Router) {

			authed.Use(m.middlewareModule.AuthHandler)
			authed.Get("/logout/{provider}", m.httpHandler.AuthHandler.Logout)
			authed.Route("/institution", func(institution chi.Router) {
				institution.Post("/", m.httpHandler.InstitutionHandler.InsertNewInstitution)
				institution.Get("/", m.httpHandler.InstitutionHandler.GetUserInstitution)
				institution.Route("/product", func(product chi.Router) {
					product.Get("/", m.httpHandler.InstitutionHandler.FindInstitutionProducts)
					product.With(m.middlewareModule.RequirePermission(permconst.ProductStatistics)).
						Get("/statistics", m.httpHandler.InstitutionHandler.GetProductStatistics)
					product.With(m.middlewareModule.RequirePermission(permconst.ProductCreate)).
						Post("/", m.httpHandler.InstitutionHandler.InsertInstitutionProduct)
					product.With(m.middlewareModule.RequirePermission(permconst.ProductUpdate)).
						Patch("/", m.httpHandler.InstitutionHandler.UpdateInstitutionProduct)
					product.With(m.middlewareModule.RequirePermission(permconst.ProductUpdate)).
						Post("/resupply", m.httpHandler.InstitutionHandler.UpdateInstitutionProductStock)
				})
			})
			authed.Route("/patient", func(patient chi.Router) {
				patient.Post("/", m.httpHandler.PatientHandler.RegisterNewPatient)
				patient.Put("/", m.httpHandler.PatientHandler.UpdatePatient)
				patient.Get("/", m.httpHandler.PatientHandler.ListPatient)
				patient.Route("/{uuid}", func(patient chi.Router) {
					patient.Get("/", m.httpHandler.PatientHandler.GetPatient)
					patient.Get("/visit", m.httpHandler.PatientHandler.ListPatientVisitsByPatientUUID)
					patient.With(m.middlewareModule.RequirePermission(permconst.VisitRead)).
						Get("/procedure/history", m.httpHandler.ProcedureHandler.GetPatientHistory)
				})
			})

			// START: /v1/visit
			authed.Route("/visit", func(visit chi.Router) {
				visit.Post("/", m.httpHandler.PatientHandler.InsertNewVisit)
				visit.Get("/", m.httpHandler.PatientHandler.ListPatientVisits)
				visit.Get("/detailed", m.httpHandler.PatientHandler.ListPatientVisitsDetailed)
				visit.Patch("/archive", m.httpHandler.PatientHandler.ArchivePatientVisit)
				visit.Get("/serial/{serial}", m.httpHandler.PatientHandler.GetPatientVisitBySerial)
				visit.Route("/{id}", func(visit chi.Router) {
					visit.Patch("/", m.httpHandler.PatientHandler.UpdatePatientVisit)
					visit.Get("/", m.httpHandler.PatientHandler.GetPatientVisits)
					visit.Get("/detail", m.httpHandler.PatientHandler.ListVisitTouchpoints)
					visit.Get("/diagnosis", m.httpHandler.DiagnosisHandler.GetByVisitID)
					visit.Post("/diagnosis", m.httpHandler.DiagnosisHandler.Save)
					visit.Delete("/diagnosis/{diagnosis_id}", m.httpHandler.DiagnosisHandler.Delete)
					visit.Get("/anamnesa", m.httpHandler.AnamnesaHandler.GetDetailedByVisitID)
					visit.Post("/anamnesa", m.httpHandler.AnamnesaHandler.Upsert)
					visit.With(m.middlewareModule.RequirePermission(permconst.VisitRead)).
						Get("/procedure", m.httpHandler.ProcedureHandler.GetByVisitID)
					visit.With(m.middlewareModule.RequirePermission(permconst.VisitUpdate)).
						Post("/procedure", m.httpHandler.ProcedureHandler.Save)
					visit.With(m.middlewareModule.RequirePermission(permconst.VisitUpdate)).
						Delete("/procedure/{procedure_id}", m.httpHandler.ProcedureHandler.Delete)
					visit.With(m.middlewareModule.RequirePermission(permconst.CompensationRead)).
						Get("/contributors", m.httpHandler.VisitContributorHandler.ListVisitContributors)
					visit.With(m.middlewareModule.RequirePermission(permconst.CompensationAssign)).
						Post("/contributors", m.httpHandler.VisitContributorHandler.AddVisitContributor)
					visit.With(m.middlewareModule.RequirePermission(permconst.CompensationAssign)).
						Delete("/contributors/{staffId}", m.httpHandler.VisitContributorHandler.DeleteVisitContributor)
				})
				visit.Get("/product", m.httpHandler.PatientHandler.ListVisitProducts)
				visit.Post("/product", m.httpHandler.PatientHandler.InsertVisitProduct)
			})
			// END: /v1/visit

			authed.Route("/visit-detail", func(visit chi.Router) {
				visit.Post("/", m.httpHandler.PatientHandler.UpsertVisitTouchpoint)
				visit.Route("/{id}", func(visit chi.Router) {
					visit.Get("/", m.httpHandler.PatientHandler.GetVisitTouchpoint)
				})
			})

			authed.Route("/journey", func(journey chi.Router) {
				journey.Route("/board", func(board chi.Router) {
					board.Get("/{id}", m.httpHandler.JourneyHandler.GetJourneyBoard)
					board.Get("/", m.httpHandler.JourneyHandler.ListJourneyBoard)
					board.With(m.middlewareModule.RequireAdministrator).
						Patch("/", m.httpHandler.JourneyHandler.UpdateJourneyBoard)
				})

				journey.Route("/point", func(point chi.Router) {
					point.Post("/", m.httpHandler.JourneyHandler.InsertNewJourneyPoint)
					point.Patch("/{id}", m.httpHandler.JourneyHandler.UpdateJourneyPoint)
					point.Patch("/rename", m.httpHandler.JourneyHandler.RenameJourneyPoint)
					point.Patch("/archive", m.httpHandler.JourneyHandler.ArchiveJourneyPoint)
					registerJourneyPointRoomRoutes(point, journeyPointRoomHandlers{
						Get: m.httpHandler.JourneyHandler.GetColumnRooms,
						Put: m.httpHandler.JourneyHandler.PutColumnRooms,
					}, m.middlewareModule)
				})

				journey.Route("/service-point", func(servicePoint chi.Router) {
					registerServicePointRoutes(servicePoint, servicePointHandlers{
						List:             m.httpHandler.JourneyHandler.ListServicePoint,
						Get:              m.httpHandler.JourneyHandler.GetServicePoint,
						Create:           m.httpHandler.JourneyHandler.InsertNewServicePoint,
						Patch:            m.httpHandler.JourneyHandler.UpdateServicePoint,
						Archive:          m.httpHandler.JourneyHandler.ArchiveServicePoint,
						GetJourneyPoints: m.httpHandler.JourneyHandler.GetRoomJourneyPoints,
						PutJourneyPoints: m.httpHandler.JourneyHandler.PutRoomJourneyPoints,
					}, m.middlewareModule)
				})
			})

			authed.Route("/odontogram", func(odontogram chi.Router) {
				odontogram.Post("/logs", m.httpHandler.OdontogramHandler.CreateEvents)
				odontogram.Get("/logs", m.httpHandler.OdontogramHandler.GetEvents)
				odontogram.Get("/", m.httpHandler.OdontogramHandler.GetSnapshot)
			})

			authed.Route("/staff", func(staff chi.Router) {
				staff.With(m.middlewareModule.RequirePermission(permconst.StaffRead)).
					Get("/", m.httpHandler.StaffHandler.ListStaff)
				staff.With(m.middlewareModule.RequirePermission(permconst.StaffRead)).
					Get("/{uuid}", m.httpHandler.StaffHandler.GetStaff)
				staff.With(m.middlewareModule.RequirePermission(permconst.StaffCreate)).
					Post("/", m.httpHandler.StaffHandler.CreateStaff)
				staff.With(m.middlewareModule.RequirePermission(permconst.StaffRoleAssign)).
					Post("/role/assign", m.httpHandler.StaffHandler.AssignRole)
				staff.With(m.middlewareModule.RequirePermission(permconst.StaffRoleAssign)).
					Delete("/role/unassign", m.httpHandler.StaffHandler.UnassignRole)
				staff.With(m.middlewareModule.RequirePermission(permconst.StaffDelete)).
					Patch("/{uuid}/deactivate", m.httpHandler.StaffHandler.DeactivateStaff)
				staff.With(m.middlewareModule.RequirePermission(permconst.StaffDelete)).
					Patch("/{uuid}/activate", m.httpHandler.StaffHandler.ActivateStaff)
			})

			authed.Route("/compensation-period", func(periods chi.Router) {
				periods.With(m.middlewareModule.RequirePermission(permconst.CompensationAssign)).
					Post("/", m.httpHandler.CompensationPeriodHandler.CreatePeriod)
				periods.With(m.middlewareModule.RequirePermission(permconst.CompensationRead)).
					Get("/", m.httpHandler.CompensationPeriodHandler.ListPeriods)
				periods.With(m.middlewareModule.RequirePermission(permconst.CompensationRead)).
					Get("/{periodId}", m.httpHandler.CompensationPeriodHandler.GetPeriod)
				periods.With(m.middlewareModule.RequirePermission(permconst.CompensationRead)).
					Get("/{periodId}/staffs", m.httpHandler.CompensationPeriodHandler.ListPeriodStaff)
				periods.With(m.middlewareModule.RequirePermission(permconst.CompensationRead)).
					Get("/{periodId}/staff/{staffId}", m.httpHandler.CompensationPeriodHandler.GetPeriodStaff)
				periods.With(m.middlewareModule.RequirePermission(permconst.CompensationAssign)).
					Post("/{periodId}/draft", m.httpHandler.CompensationPeriodHandler.DraftPeriod)
				periods.With(m.middlewareModule.RequirePermission(permconst.CompensationFinalize)).
					Post("/{periodId}/finalize", m.httpHandler.CompensationPeriodHandler.FinalizePeriod)
				periods.With(m.middlewareModule.RequirePermission(permconst.CompensationFinalize)).
					Post("/{periodId}/reopen", m.httpHandler.CompensationPeriodHandler.ReopenPeriod)
				periods.With(m.middlewareModule.RequirePermission(permconst.CompensationFinalize)).
					Delete("/{periodId}", m.httpHandler.CompensationPeriodHandler.DeletePeriod)
			})

			// Worksheet routes (compensation RBAC)
			authed.Route("/worksheet", func(ws chi.Router) {
				ws.With(m.middlewareModule.RequirePermission(permconst.CompensationAssign)).
					Post("/", m.httpHandler.WorksheetHandler.CreateWorksheet)
				ws.With(m.middlewareModule.RequirePermission(permconst.CompensationRead)).
					Get("/", m.httpHandler.WorksheetHandler.ListWorksheets)
				ws.Route("/{id}", func(ws chi.Router) {
					ws.With(m.middlewareModule.RequirePermission(permconst.CompensationRead)).
						Get("/", m.httpHandler.WorksheetHandler.GetWorksheet)
					ws.With(m.middlewareModule.RequirePermission(permconst.CompensationRead)).
						Get("/commissions", m.httpHandler.WorksheetHandler.ListWorksheetCommissions)
					ws.With(m.middlewareModule.RequirePermission(permconst.CompensationAssign)).
						Post("/generate", m.httpHandler.WorksheetHandler.GenerateWorksheetCommissions)
					ws.With(m.middlewareModule.RequirePermission(permconst.CompensationAssign)).
						Patch("/", m.httpHandler.WorksheetHandler.PatchWorksheet)
					ws.With(m.middlewareModule.RequirePermission(permconst.CompensationAssign)).
						Delete("/", m.httpHandler.WorksheetHandler.DeleteWorksheet)
					ws.With(m.middlewareModule.RequirePermission(permconst.CompensationFinalize)).
						Post("/finalize", m.httpHandler.WorksheetHandler.FinalizeWorksheet)
				})
			})

			authed.Route("/compensation/wages", func(wages chi.Router) {
				wages.With(m.middlewareModule.RequirePermission(permconst.CompensationManage)).
					Get("/", m.httpHandler.WageHandler.ListWages)
				wages.With(m.middlewareModule.RequirePermission(permconst.CompensationManage)).
					Put("/", m.httpHandler.WageHandler.UpsertWage)
				wages.With(m.middlewareModule.RequirePermission(permconst.CompensationManage)).
					Delete("/{wageId}", m.httpHandler.WageHandler.DeleteWage)
			})

			authed.Route("/compensation/staff-wages", func(snapshots chi.Router) {
				snapshots.With(m.middlewareModule.RequirePermission(permconst.CompensationManage)).
					Post("/generate", m.httpHandler.WageSnapshotHandler.Generate)
				snapshots.With(m.middlewareModule.RequirePermission(permconst.CompensationManage)).
					Get("/", m.httpHandler.WageSnapshotHandler.List)
				snapshots.With(m.middlewareModule.RequirePermission(permconst.CompensationManage)).
					Patch("/{id}", m.httpHandler.WageSnapshotHandler.Update)
				snapshots.With(m.middlewareModule.RequirePermission(permconst.CompensationManage)).
					Delete("/{id}", m.httpHandler.WageSnapshotHandler.Delete)
			})

			// Visit-commissions: authed only; usecase enforces admin/compensation.* OR self
			authed.Route("/visit-commissions", func(vc chi.Router) {
				vc.Post("/generate", m.httpHandler.VisitCommissionHandler.GenerateVisitCommissions)
				vc.Get("/", m.httpHandler.VisitCommissionHandler.ListVisitCommissions)
				vc.Route("/{id}", func(vc chi.Router) {
					vc.Patch("/", m.httpHandler.VisitCommissionHandler.PatchCommissionItem)
					vc.Delete("/", m.httpHandler.VisitCommissionHandler.ArchiveVisitCommission)
				})
			})

			// Recall: doctor reminder for next scheduled control or appointment
			authed.Route("/recall", func(recall chi.Router) {
				recall.Post("/", m.httpHandler.RecallHandler.CreateRecall)
				recall.Get("/", m.httpHandler.RecallHandler.ListRecalls)
				recall.Get("/patient/{uuid}/next", m.httpHandler.RecallHandler.GetNextRecallByPatient)
				recall.Patch("/", m.httpHandler.RecallHandler.UpdateRecall)
				recall.Delete("/", m.httpHandler.RecallHandler.DeleteRecall)
			})

			// Lookup endpoints — autocomplete sources for diagnosis / anamnesa / procedure forms.
			// ICD-10 is global reference data; doctor and nurse searches are institution-scoped.
			authed.Get("/icd10/search", m.httpHandler.ICD10Handler.Search)
			authed.Get("/doctor/search", m.httpHandler.PractitionerHandler.SearchDoctors)
			authed.Get("/nurse/search", m.httpHandler.PractitionerHandler.SearchNurses)
			authed.With(m.middlewareModule.RequirePermission(permconst.VisitRead)).
				Get("/icd9cm/search", m.httpHandler.ProcedureHandler.SearchICD9CM)
		})

		v1.Route("/auth", func(auth chi.Router) {

			auth.Get("/{provider}/callback", m.httpHandler.AuthHandler.GetAuthCallbackFunction)
			auth.Get("/{provider}", m.httpHandler.AuthHandler.BeginAuthProviderCallback)
			auth.Get("/jwt", m.httpHandler.AuthHandler.GetTokenFromTokenKey)
			auth.Post("/pseudologin", m.httpHandler.AuthHandler.PseudoLogin)

			// New authentication endpoints
			auth.Post("/refresh", m.httpHandler.AuthHandler.RefreshToken)
			auth.Post("/logout", m.httpHandler.AuthHandler.LogoutSession)
			auth.Post("/logout-all", m.httpHandler.AuthHandler.LogoutAllSessions)
			auth.Get("/sessions", m.httpHandler.AuthHandler.GetUserSessions)

			auth.Group(func(authenticate chi.Router) {
				authenticate.Post("/get-login", m.httpHandler.AuthHandler.GetLoginByToken)
				authenticate.Get("/verify", m.httpHandler.AuthHandler.GetUserFromToken)

			})
		})

		v1.Route("/admin", func(admin chi.Router) {
			admin.Use(m.middlewareModule.AuthHandler)
			admin.Route("/product", func(product chi.Router) {
				product.With(m.middlewareModule.RequirePermission(permconst.ProductRead)).
					Get("/", m.httpHandler.ProductHandler.ListMstProduct)
				product.With(m.middlewareModule.RequirePermission(permconst.ProductCreate)).
					Post("/", m.httpHandler.ProductHandler.InsertMstProduct)
				product.With(m.middlewareModule.RequirePermission(permconst.ProductUpdate)).
					Patch("/", m.httpHandler.ProductHandler.UpdateMstProduct)
				product.With(m.middlewareModule.RequirePermission(permconst.ProductDelete)).
					Delete("/", m.httpHandler.ProductHandler.DeleteMstProduct)
			})
		})
	})
	r.Route("/v2", func(v2 chi.Router) {
		v2.Use(m.middlewareModule.AuthHandler)
		v2.Route("/journey/board", func(board chi.Router) {
			board.Get("/", m.httpHandler.JourneyHandler.ListJourneyBoardV2)
			board.Get("/{id}", m.httpHandler.JourneyHandler.GetJourneyBoardV2)
		})
	})
	r.Get("/ping", m.httpHandler.AuthHandler.PingAPI)

	return r
}

func (s *Server) HelloWorldHandler(w http.ResponseWriter, r *http.Request) {
	resp := make(map[string]string)
	resp["message"] = "Hello World"

	jsonResp, err := json.Marshal(resp)
	if err != nil {
		log.Fatalf("error handling JSON marshal. Err: %v", err)
	}

	_, _ = w.Write(jsonResp)
}

func (s *Server) healthHandler(w http.ResponseWriter, r *http.Request) {
	// jsonResp, _ := json.Marshal(s.db.Health())
	// _, _ = w.Write(jsonResp)
}

func (s *Server) logout(res http.ResponseWriter, req *http.Request) {
	gothic.Logout(res, req)
	res.Header().Set("Location", "/")
	res.WriteHeader(http.StatusTemporaryRedirect)
}
