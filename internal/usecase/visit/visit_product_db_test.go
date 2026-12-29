package visit

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"sync"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	xormlib "github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	institutionrepo "github.com/faisalhardin/medilink/internal/repo/institution"
)

// productFixture is one clinic-A visit with the real visit-product and stock repos.
type productFixture struct {
	*serialDB
	uc      *VisitUC
	visitID int64
}

func newProductFixture(t *testing.T) *productFixture {
	t.Helper()
	d := newSerialDB(t)
	d.mustCreate(t, serialClinicA, 101)
	d.exec(t, `INSERT INTO mdl_mst_patient_institution (id, "uuid", "name") VALUES (101, 'patient', 'p')`)
	d.exec(t, `
		CREATE TABLE mdl_trx_institution_product (
			id serial4 PRIMARY KEY, "name" varchar, id_mst_product int8 NULL, id_mst_institution int8 NOT NULL,
			price numeric NOT NULL, is_item bool NOT NULL, is_treatment bool NOT NULL DEFAULT false,
			create_time timestamptz NULL, update_time timestamptz NULL, delete_time timestamptz NULL
		);
		CREATE TABLE mdl_dtl_institution_product_stock (
			id serial4 PRIMARY KEY, quantity int8 NOT NULL, unit_type varchar NOT NULL DEFAULT 'pcs',
			id_trx_institution_product int8 NOT NULL,
			create_time timestamptz NULL, update_time timestamptz NULL, delete_time timestamptz NULL
		);
		INSERT INTO mdl_trx_institution_product (name, id_mst_institution, price, is_item)
			SELECT 'item ' || n, 1, 10000, true FROM generate_series(1, 40) n;
		INSERT INTO mdl_dtl_institution_product_stock (id_trx_institution_product, quantity)
			SELECT n, 100 FROM generate_series(1, 40) n;`)
	return &productFixture{
		serialDB: d,
		visitID:  d.visitID(t, 101),
		uc: &VisitUC{
			PatientDB:       d.repo,
			InstitutionRepo: institutionrepo.NewInstitutionDB(&institutionrepo.Conn{DB: d.conn}),
			Transaction:     xormlib.NewTransaction(d.conn),
		},
	}
}

// save posts the body as the HTTP handler receives it.
func (f *productFixture) save(t *testing.T, products string) error {
	t.Helper()
	var req model.UpsertTrxVisitProductRequest
	if err := json.Unmarshal([]byte(`{"products":`+products+`}`), &req); err != nil {
		t.Fatalf("decode %s: %v", products, err)
	}
	req.IDTrxPatientVisit = f.visitID
	ctx := auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{InstitutionID: serialClinicA, UUID: testCallerUUID})
	return f.uc.UpsertVisitProduct(ctx, req)
}

func (f *productFixture) mustSave(t *testing.T, products string) {
	t.Helper()
	if err := f.save(t, products); err != nil {
		t.Fatalf("save %s: %v", products, err)
	}
}

func (f *productFixture) assert(t *testing.T, query string, want ...string) {
	t.Helper()
	if got := f.rows(t, query); !reflect.DeepEqual(got, append([]string{}, want...)) {
		t.Fatalf("%s: got %q want %q", query, got, want)
	}
}

const (
	liveLines = `SELECT id_trx_institution_product || 'x' || quantity || ' total=' || trim_scale(total_price) ||
		' adj=' || COALESCE(trim_scale(adjusted_price)::text, 'null')
		FROM mdl_trx_visit_product WHERE delete_time IS NULL ORDER BY id_trx_institution_product`
	stockOfFirst = `SELECT quantity FROM mdl_dtl_institution_product_stock WHERE id_trx_institution_product = 1`
)

func TestVisitProductDB_RemoveLineWithAbsoluteDiscount(t *testing.T) {
	f := newProductFixture(t)
	f.mustSave(t, `[{"id":1,"quantity":2,"discount_price":1000}]`)
	f.mustSave(t, `[{"id":1,"quantity":0,"discount_price":1000}]`)
	f.assert(t, liveLines)
	f.assert(t, stockOfFirst, "100")
	// A repeated removal inserts nothing.
	f.mustSave(t, `[{"id":1,"quantity":0,"discount_price":1000}]`)
	f.assert(t, liveLines)
}

func TestVisitProductDB_AdjustedPriceZeroNullAndNegative(t *testing.T) {
	f := newProductFixture(t)
	f.mustSave(t, `[{"id":1,"quantity":1,"adjusted_price":0}]`)
	f.assert(t, liveLines, "1x1 total=10000 adj=0")
	// No upper bound: a value above the line total is kept.
	f.mustSave(t, `[{"id":1,"quantity":1,"adjusted_price":25000}]`)
	f.assert(t, liveLines, "1x1 total=10000 adj=25000")
	f.mustSave(t, `[{"id":1,"quantity":1}]`)
	f.assert(t, liveLines, "1x1 total=10000 adj=null")
	if err := f.save(t, `[{"id":1,"quantity":2,"adjusted_price":-1}]`); err == nil {
		t.Fatal("negative adjusted_price saved")
	}
	f.assert(t, liveLines, "1x1 total=10000 adj=null")
	f.assert(t, stockOfFirst, "99")
}

func TestVisitProductDB_EditKeepsSoldPriceAndFractionalTotal(t *testing.T) {
	f := newProductFixture(t)
	f.mustSave(t, `[{"id":1,"quantity":1}]`)
	f.exec(t, `UPDATE mdl_trx_institution_product SET price = 15000`)
	f.mustSave(t, `[{"id":1,"quantity":1,"discount_rate":0.00001}]`)
	f.assert(t, liveLines, "1x1 total=9999.9 adj=null")
	// The client echoes the fractional total back on the next save.
	f.mustSave(t, `[{"id":1,"quantity":2,"total_price":9999.9,"price":10000}]`)
	f.assert(t, liveLines, "1x2 total=20000 adj=null")
}

func TestVisitProductDB_MoreThanThirtyLines(t *testing.T) {
	f := newProductFixture(t)
	f.mustSave(t, `[{"id":1,"quantity":3}]`)
	body := `[{"id":1,"quantity":3}`
	for id := 2; id <= 40; id++ {
		body += `,{"id":` + strconv.Itoa(id) + `,"quantity":1}`
	}
	f.mustSave(t, body+`]`)
	// Keep the 39 newer lines and omit the oldest: it must be restocked.
	rest := `[{"id":2,"quantity":1}`
	for id := 3; id <= 40; id++ {
		rest += `,{"id":` + strconv.Itoa(id) + `,"quantity":1}`
	}
	f.mustSave(t, rest+`]`)
	f.assert(t, stockOfFirst, "100")
	f.assert(t, `SELECT count(*) FROM mdl_trx_visit_product WHERE delete_time IS NULL`, "39")
}

func TestVisitProductDB_ConcurrentSavesMoveStockOnce(t *testing.T) {
	f := newProductFixture(t)
	f.mustSave(t, `[{"id":1,"quantity":2}]`)
	for _, step := range []struct{ body, stock string }{
		{`[{"id":1,"quantity":5}]`, "95"},
		{`[{"id":1,"quantity":0}]`, "100"},
	} {
		var wg sync.WaitGroup
		errs := make([]error, 8)
		for i := range errs {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				errs[i] = f.save(t, step.body)
			}(i)
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("save %s: %v", step.body, err)
			}
		}
		f.assert(t, stockOfFirst, step.stock)
	}
	f.assert(t, liveLines)
}
