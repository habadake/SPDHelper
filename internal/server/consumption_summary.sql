-- dpxhhz18. Only the current product card supplies the descriptive fields.
-- Keep the original unrounded price and settlement amounts until after grouping.
SELECT dept, goods_id, MAX(goods_name), MAX(spec), unit,
       ROUND(price, 2), ROUND(SUM(qty), 2), ROUND(SUM(amount), 2),
       mode_name, IF(charging = 1, '是', '否'), second_kind, third_kind,
       supplier,
       certificate,
       MAX(icd_code),
       MAX(platform_code),
       MAX(his_code),
       MAX(manufacturer),
       kind18, kind18_content, volume, finance_classify
FROM (
    SELECT org.ename AS dept, SUBSTRING_INDEX(t.hos_goods_id, '-', -1) AS goods_id,
           g.goods_name, g.goods_gg AS spec, t.hos_unit AS unit,
           t.price, t.settle_qty AS qty, t.settle_amount AS amount,
           CASE t.pur_mode
               WHEN 10 THEN '低值' WHEN 15 THEN '低值' WHEN 16 THEN '单元包'
               WHEN 20 THEN '高值' WHEN 25 THEN '高值' WHEN 60 THEN '试剂'
               ELSE '其他'
           END AS mode_name,
           g.charging,
           IFNULL(k2.kind_name, k3.parent_name) AS second_kind, k3.kind_name AS third_kind,
           t.prov_name AS supplier, t.certificate_code AS certificate,
           g.icd_code,
           g.hit_code      AS platform_code,
           g.erp_code      AS his_code,
           g.hos_mfrs_name AS manufacturer,
           IF(ext.kind18 = 1, '是', '否') AS kind18, dict.ename AS kind18_content,
           IF(t.normal_contract_id IS NULL, '否', '是') AS volume, ext.finance_classify
    FROM hos_out_un_balance t
    LEFT JOIN hos_goods_info g ON g.id = t.hos_goods_id
    LEFT JOIN hos_goods_info_ext ext ON ext.goods_id = g.id
    LEFT JOIN sys_dict_value dict ON dict.dict_id = 'KIND18' AND dict.val = ext.kind18_content
    LEFT JOIN (
        SELECT b.id, b.kind_name
        FROM hos_kindcode a JOIN hos_kindcode b ON b.p_id = a.id
        WHERE a.p_id IS NULL
    ) k2 ON k2.id = g.lbsx
    LEFT JOIN (
        SELECT c.id, c.kind_name, b.kind_name AS parent_name
        FROM hos_kindcode a JOIN hos_kindcode b ON b.p_id = a.id
        JOIN hos_kindcode c ON c.p_id = b.id
        WHERE a.p_id IS NULL
    ) k3 ON k3.id = g.lbsx
    LEFT JOIN sicker_use_list sulo ON sulo.out_bill_id = t.out_billid AND sulo.epc_code = t.goods_code
    LEFT JOIN sicker_use su ON su.id = sulo.p_id
    LEFT JOIN in_stock isk ON isk.id = t.out_billid
    LEFT JOIN sicker_use_list suli ON suli.out_bill_id = isk.out_bill_id AND suli.epc_code = t.goods_code
    LEFT JOIN sicker_use sui ON sui.id = suli.p_id
    LEFT JOIN sys_org org ON org.id = COALESCE(sui.operation_room, su.operation_room, t.out_dept_id)
    WHERE t.out_date >= ? AND t.out_date < ?
    /* filters */
) detail
GROUP BY dept, goods_id, unit, price, mode_name, charging, second_kind, third_kind,
         supplier, certificate, volume, kind18, kind18_content, finance_classify
HAVING SUM(amount) <> 0
ORDER BY dept ASC, CAST(goods_id AS UNSIGNED) ASC
