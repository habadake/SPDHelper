package server

import (
	"database/sql"
	"testing"
)

func TestLevelStockAggregatesPackagesByDepartmentAndGoods(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
CREATE TABLE hos_stockpile_level(hos_id, dept_code, goods_id, qty);
CREATE TABLE sys_org(id, corp_id, ename, cname, erp_code);
CREATE TABLE hos_goods_info(id, erp_code, goods_name, goods_gg, hos_mfrs_name, prov_id, charging);
CREATE TABLE bas_company_info(id, cname);
INSERT INTO sys_org VALUES ('a','H','A','甲','001'), ('b','H','B','乙','002');
INSERT INTO hos_goods_info VALUES ('goods-012','H01','纱布','5cm','厂','p','1'), ('goods-013','','棉签','','',NULL,'0');
INSERT INTO bas_company_info VALUES ('p','供应商');
INSERT INTO hos_stockpile_level VALUES
 ('H','a','goods-012',5), ('H','a','goods-012',5), ('H','a','goods-012',-1.5),
 ('H','b','goods-012',3), ('H','b','goods-013',-2),
 ('H','a','goods-013',2), ('H','a','goods-013',-2), ('X','a','goods-012',90);`)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := readLevelStock(t.Context(), db, "H")
	if err != nil {
		t.Fatal(err)
	}
	want := levelStockRow{DeptID: "a", Department: "A（001）", GoodsID: "012", HIS: "H01", Name: "纱布", Spec: "5cm", Maker: "厂", Supplier: "供应商", Charging: "是", Qty: "8.5"}
	if len(rows) != 3 || rows[0] != want || rows[1].DeptID != "b" || rows[1].Qty != "3" || rows[2].Qty != "-2" || rows[2].Charging != "否" {
		t.Fatalf("unexpected stock: %+v", rows)
	}
}
