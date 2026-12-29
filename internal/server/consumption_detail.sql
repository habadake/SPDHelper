-- 00Dashboard/消耗查询汇总表hy.rpx. The time scan uses the OUT_DATE index
-- (out_date, status, pur_mode, hos_id, primary key), including ties at a page boundary.
SELECT t.id, t.out_date, IFNULL(org.ename, ''),
       CAST(SUBSTRING_INDEX(t.hos_goods_id, '-', -1) AS UNSIGNED),
       COALESCE(sui.id, su.id, '')
FROM hos_out_un_balance t FORCE INDEX (OUT_DATE)
/* product filter */
LEFT JOIN sicker_use_list sulo ON sulo.out_bill_id = t.out_billid AND sulo.epc_code = t.goods_code
LEFT JOIN sicker_use su ON su.id = sulo.p_id
LEFT JOIN in_stock isk ON isk.id = t.out_billid
LEFT JOIN sicker_use_list suli ON suli.out_bill_id = isk.out_bill_id AND suli.epc_code = t.goods_code
LEFT JOIN sicker_use sui ON sui.id = suli.p_id
LEFT JOIN sys_org org ON org.id = COALESCE(sui.operation_room, su.operation_room, t.out_dept_id)
WHERE t.out_date >= ? AND t.out_date < ?
/* filters */
ORDER BY t.out_date, t.status, t.pur_mode, t.hos_id, t.id
LIMIT ? OFFSET ?

-- page
SELECT SUBSTRING_INDEX(t.hos_goods_id, '-', -1) AS goods_id, t.hos_goods_name AS name, t.goods_gg AS spec,
       page.dept AS dept, t.out_date AS used_at, k.kind_name AS third_kind,
       t.hos_unit AS unit, t.price AS price, t.settle_qty AS qty, t.settle_amount AS amount,
       g.hos_mfrs_name AS manufacturer, parent.kind_name AS second_kind,
       /* bill */ AS bill, t.out_dept_name AS stock_dept,
       CASE t.pur_mode WHEN 10 THEN '低值' WHEN 15 THEN '低值' WHEN 16 THEN '单元包'
            WHEN 20 THEN '高值' WHEN 25 THEN '高值' WHEN 60 THEN '试剂' ELSE '其他' END AS mode,
       IF(g.charging = 1, '是', '否') AS charging, t.prov_name AS supplier,
       DATE(t.expdt_end_date) AS expiry, t.batch_code AS batch, t.certificate_code AS certificate, g.icd_code AS icd_code, g.hit_code AS platform_code, g.erp_code AS his_code, t.batch_id AS delivery, IF (t.normal_contract_id IS NULL, '否', '是') AS volume,
       su.patient_id AS record_no, p.cname AS patient_name
FROM (/* keys */) page
JOIN hos_out_un_balance t ON t.id = CONVERT(page.row_id USING utf8)
LEFT JOIN hos_goods_info g ON g.id = t.hos_goods_id
LEFT JOIN hos_kindcode k ON k.id = g.lbsx
LEFT JOIN hos_kindcode parent ON parent.id = k.p_id
LEFT JOIN sicker_use su ON su.id = CONVERT(page.use_id USING utf8)
LEFT JOIN his_jf_patient_info p ON p.id = su.id AND p.hos_id = su.hos_id
ORDER BY page.seq
LIMIT ?
