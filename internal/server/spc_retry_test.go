package server

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/sijms/go-ora/v2"
)

type spcMockConverter struct{}

func (spcMockConverter) ConvertValue(value any) (driver.Value, error) {
	if out, ok := value.(go_ora.Out); ok {
		return out, nil
	}
	return driver.DefaultParameterConverter.ConvertValue(value)
}

type spcMockOutput string

func (output spcMockOutput) Match(value driver.Value) bool {
	out, ok := value.(go_ora.Out)
	if !ok || out.Size <= 0 {
		return false
	}
	dest, ok := out.Dest.(*sql.NullString)
	if !ok {
		return false
	}
	*dest = sql.NullString{String: string(output), Valid: true}
	return true
}

func TestSPCRetryBindsSourceDataAndCommitsEachSuccessfulProcedure(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.ValueConverterOption(spcMockConverter{}), sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	rows, err := spcIDs([]string{"0002", "h00a2|hosGood-2", "3"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("IDs: %+v, %v", rows, err)
	}
	goodsID := "h00a2|hosGood-2"
	mock.ExpectQuery(spcMaterialQuery+"?,?)").WithArgs(goodsID, "h00a2|hosGood-3").
		WillReturnRows(sqlmock.NewRows([]string{"id", "erp_code", "goods_name", "goods_gg", "mfrs_name", "supplier",
			"price", "unit", "prov_id", "code", "pinyin", "made", "mfrs_id", "kind_name", "pur_mode", "icd_code", "manager_kind", "charging"}).
			AddRow(goodsID, "000012", "导管", "2 mm", "厂家", "供应商", "12.3400", "支", "prov-2",
				"goods-code", "DG", "国产", "7", "耗材", "10", "med-code", "2", "1"))
	ctx := context.Background()
	if err := readSPCMaterials(ctx, db, rows); err != nil {
		t.Fatal(err)
	}
	if rows[0].ID != "0002" || rows[1].SPC101 != "未找到物资" || rows[1].SPC102 != "未找到物资" {
		t.Fatalf("unexpected preview: %+v", rows)
	}

	mock.ExpectBegin()
	mock.ExpectExec(spc101SQL).WithArgs(goodsID, "prov-2", "供应商", "goods-code", "导管", "DG",
		"2 mm", "国产", "7", "厂家", "支", "12.3400", "耗材", "耗材", "10", "med-code", "000012", "2", "1",
		spcMockOutput("0"), spcMockOutput("完成"), spcMockOutput("")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectCommit()
	mock.ExpectBegin()
	mock.ExpectExec(spc102SQL).WithArgs("000012", "med-code", "2", "耗材", "1", "厂家", goodsID,
		spcMockOutput("-1"), spcMockOutput("编码冲突"), spcMockOutput("")).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()

	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for i := range rows {
		retrySPCRow(ctx, conn, time.Second, &rows[i])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	if rows[0].SPC101 != "成功 · 完成" || rows[0].SPC102 != "失败 · -1 编码冲突" {
		t.Fatalf("unexpected procedure results: %+v", rows[0])
	}
}
