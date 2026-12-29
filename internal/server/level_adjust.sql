SELECT s.id                                             AS id,
       s.hos_id                                         AS hosId,
       s.dept_code                                      AS deptCode,
       s.dept_name                                      AS deptName,
       s.dept_his_code                                  AS deptHisCode,
       s.goods_id                                       AS goodsId,
       COALESCE(NULLIF(s.goods_name, ''), g.goods_name) AS goodsName,
       COALESCE(NULLIF(s.goods_gg, ''), g.goods_gg)     AS goodsGg,
       g.made                                           AS made,
       s.manufacturer                                   AS manufacturer,
       s.version                                        AS version,
       s.qty                                            AS qty,
       s.use_qty                                        AS useQty,
       s.return_qty                                     AS returnQty,
       s.price                                          AS price,
       s.his_ls_price                                   AS hisLsPrice,
       s.unit                                           AS unit,
       s.pkg_id                                         AS pkgId,
       s.unique_code                                    AS uniqueCode,
       s.per_qty                                        AS perQty,
       s.batch_code                                     AS batchCode,
       s.batch_id                                       AS batchId,
       SUBSTR(s.expdt_end_date, 1, 19)                  AS expdtEndDate,
       s.his_batch_id                                   AS hisBatchId,
       s.certificate_code                               AS certificateCode,
       s.bill_id                                        AS billId,
       s.p_row_id                                       AS prowId
/* posting columns */
FROM hos_stockpile_level s
         LEFT JOIN hos_goods_info g ON g.id = s.goods_id AND g.hos_id = s.hos_id
WHERE s.hos_id = ?
  AND s.dept_code = ?
