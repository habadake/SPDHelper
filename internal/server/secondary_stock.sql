-- Quantity follows listStockPileDetail. The amount uses the current material price.
SELECT SUBSTRING_INDEX(s.hos_goods_id, '-', -1),
       COALESCE(NULLIF(b.hos_goods_name, ''), g.goods_name, ''),
       COALESCE(g.goods_gg, ''),
       COALESCE(g.hos_mfrs_name, ''),
       COALESCE(NULLIF(d.ename, ''), NULLIF(d.cname, ''), w.dept_id, ''),
       s.qty - COALESCE(split.qty, 0) - COALESCE(reserved.qty, 0),
       COALESCE(s.batch_no, ''),
       COALESCE(c.cname, ''),
       COALESCE(g.price, 0),
       (s.qty - COALESCE(split.qty, 0) - COALESCE(reserved.qty, 0)) * COALESCE(g.price, 0),
       COALESCE(DATE_FORMAT(b.product_date, '%Y-%m-%d'), ''),
       COALESCE(DATE_FORMAT(s.expdt_end_date, '%Y-%m-%d'), ''),
       COALESCE(DATE_FORMAT(s.in_time, '%Y-%m-%d %H:%i:%s'), ''),
       IF(g.temp_purchase = '1', '是', '否'),
       IF(EXISTS (SELECT 1
                  FROM hos_contract_item_list ci
                           JOIN hos_contract hc ON hc.id = ci.contract_id
                  WHERE ci.hos_goods_id = g.id
                    AND hc.hos_id = s.hos_id
                    AND hc.status = '20'
                    AND NOW() >= hc.begin_date
                    AND (hc.end_date IS NULL OR NOW() <= hc.end_date)), '是', '否'),
       COALESCE(b.certificate_code, ''),
       COALESCE(g.icd_code, ''),
       COALESCE(g.erp_code, ''),
       COALESCE(g.hit_code, ''),
       CASE WHEN g.pur_mode = 20 THEN COALESCE(NULLIF(code.wym_code, ''), s.unique_code, '') ELSE '' END,
       CASE g.pur_mode WHEN 10 THEN '低值' WHEN 20 THEN '高值' WHEN 60 THEN '试剂' ELSE '' END,
       COALESCE(k.kind_name, '')
FROM hos_stockpile s
         JOIN stoc_info w ON w.id = s.stoc_id AND w.hos_id = s.hos_id
         JOIN hos_goods_info g ON g.id = s.hos_goods_id AND g.hos_id = s.hos_id
         LEFT JOIN sys_org d ON d.id = w.dept_id AND d.corp_id = s.hos_id
         LEFT JOIN (SELECT stockpile_id, SUM(qty) AS qty FROM hos_stockpile_split GROUP BY stockpile_id) split
                   ON split.stockpile_id = s.id
         LEFT JOIN (SELECT stockpile_id, SUM(qty) AS qty
                    FROM hos_taking_stock
                    WHERE kind = '100'
                    GROUP BY stockpile_id) reserved ON reserved.stockpile_id = s.id
         LEFT JOIN bas_company_info c ON c.id = COALESCE(NULLIF(s.prov_id, ''), g.prov_id)
         LEFT JOIN distr_bill_list b ON b.id = COALESCE(
        (SELECT d.id
         FROM distr_bill_list d
         WHERE d.id = s.big_batch_code
           AND d.hos_goods_id = s.hos_goods_id),
        (SELECT d.id
         FROM distr_bill_list d
         WHERE d.bill_id = s.batch_id
           AND d.hos_goods_id = s.hos_goods_id
           AND d.batch_code = s.batch_no
           AND d.expdt_end_date <=> s.expdt_end_date
         ORDER BY d.id
         LIMIT 1))
         LEFT JOIN distr_bill_code code ON code.id = (SELECT dc.id
                                                      FROM distr_bill_code dc
                                                      WHERE g.pur_mode = 20
                                                        AND s.unique_code <> ''
                                                        AND dc.bill_id = s.batch_id
                                                        AND dc.unique_code = s.unique_code
                                                      ORDER BY dc.id
                                                      LIMIT 1)
         LEFT JOIN hos_kindcode k ON k.id = g.lbsx AND k.hos_id = s.hos_id
WHERE s.hos_id = ?
  AND s.qty > 0
