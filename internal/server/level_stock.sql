-- Sum package balances before joining the current department and material records.
SELECT s.dept_code,
       COALESCE(NULLIF(d.ename, ''), d.cname, s.dept_code),
       COALESCE(d.erp_code, ''),
       s.goods_id,
       COALESCE(g.erp_code, ''),
       COALESCE(g.goods_name, ''),
       COALESCE(g.goods_gg, ''),
       COALESCE(g.hos_mfrs_name, ''),
       COALESCE(c.cname, ''),
       CASE WHEN g.charging = '1' THEN '是' ELSE '否' END,
       s.qty
FROM (SELECT hos_id, dept_code, goods_id, SUM(qty) AS qty
      FROM hos_stockpile_level
      WHERE hos_id = ?
        AND qty <> 0
      GROUP BY hos_id, dept_code, goods_id
      HAVING SUM(qty) <> 0) s
         LEFT JOIN sys_org d ON d.id = s.dept_code AND d.corp_id = s.hos_id
         LEFT JOIN hos_goods_info g ON g.id = s.goods_id
         LEFT JOIN bas_company_info c ON c.id = g.prov_id
ORDER BY d.ename, s.dept_code, s.goods_id
