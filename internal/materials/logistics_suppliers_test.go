package materials

import (
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestLogisticsSuppliers(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectBegin()
	mock.ExpectQuery(`FROM lmm_bas_company_info c JOIN bas_company_info b ON b\.id = c\.id WHERE b\.status = 1`).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("l1", "后勤供应商"))
	mock.ExpectCommit()
	service := Service{DB: db, QueryTimeout: time.Second}
	result, err := service.LogisticsSuppliers(t.Context())
	if err != nil || len(result) != 1 || result[0] != (Supplier{ID: "l1", Name: "后勤供应商"}) {
		t.Fatal(result, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
