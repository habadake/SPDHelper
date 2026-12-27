-- 00Dashboard/物资入库分类汇总三.rpx
SELECT IFNULL(items.prov_name, '') AS prov_name,
       IFNULL(items.kind_name, '') AS kind_name,
       HEX(WEIGHT_STRING(CONVERT(IFNULL(items.kind_name, '') USING gbk) COLLATE gbk_chinese_ci)) AS kind_order,
       SUM(IFNULL(items.settle_amount, 0)) AS settle_amount,
       items.sort
FROM (
    SELECT hob.prov_id, hob.prov_name, '合计' AS kind_name, SUM(hobd.settle_amount) AS settle_amount, 0 AS sort
    FROM hos_out_balance hob
    JOIN hos_out_balance_detail hobd ON hob.id = hobd.bill_id
    WHERE hob.status >= 20 AND hob.settle_month = ? AND (? IS NULL OR hob.prov_id = ?)
    GROUP BY hob.prov_id, hob.prov_name

    UNION ALL
    SELECT hob.prov_id, hob.prov_name, '带量', SUM(hobd.settle_amount), 1
    FROM hos_out_balance hob
    JOIN hos_out_balance_detail hobd ON hob.id = hobd.bill_id
    WHERE hob.status >= 20 AND hob.settle_month = ? AND (? IS NULL OR hob.prov_id = ?)
      AND hobd.normal_contract_id IS NOT NULL
    GROUP BY hob.prov_id, hob.prov_name

    UNION ALL
    SELECT hob.prov_id, hob.prov_name, '非带量', SUM(hobd.settle_amount), 2
    FROM hos_out_balance hob
    JOIN hos_out_balance_detail hobd ON hob.id = hobd.bill_id
    WHERE hob.status >= 20 AND hob.settle_month = ? AND (? IS NULL OR hob.prov_id = ?)
      AND hobd.normal_contract_id IS NULL
    GROUP BY hob.prov_id, hob.prov_name

    UNION ALL
    SELECT hob.prov_id, hob.prov_name, hkc.kind_name, SUM(hobd.settle_amount), 3
    FROM hos_out_balance hob
    JOIN hos_out_balance_detail hobd ON hob.id = hobd.bill_id
    LEFT JOIN hos_goods_info hgi ON hgi.id = hobd.hos_goods_id
    LEFT JOIN hos_kindcode hkc ON hkc.id = hgi.lbsx
    WHERE hob.status >= 20 AND hob.settle_month = ? AND (? IS NULL OR hob.prov_id = ?)
    GROUP BY hob.prov_id, hob.prov_name, hkc.kind_name

    UNION ALL
    SELECT seed.prov_id, seed.prov_name, hkc.kind_name, 0, 3
    FROM (
        SELECT hob.prov_id, hob.prov_name, hob.hos_id
        FROM hos_out_balance hob
        WHERE hob.status >= 20 AND hob.settle_month = ? AND (? IS NULL OR hob.prov_id = ?)
        LIMIT 1
    ) seed
    JOIN hos_kindcode hkc ON hkc.hos_id = seed.hos_id
    WHERE NOT EXISTS (SELECT 1 FROM hos_kindcode child WHERE child.p_id = hkc.id)
) items
GROUP BY items.prov_id, items.prov_name, items.kind_name, items.sort
ORDER BY CONVERT(REPLACE(REPLACE(REPLACE(REPLACE(prov_name, '（', ''), '）', ''), '(', ''), ')', '') USING gbk)
         COLLATE gbk_chinese_ci ASC, prov_name ASC, items.sort ASC, kind_order ASC
