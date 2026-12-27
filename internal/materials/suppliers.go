package materials

import (
	"context"
	"database/sql"
)

type Supplier struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const supplierSQL = `SELECT DISTINCT hc.prov_id, COALESCE(bci.cname, '')
FROM hos_collector hc
INNER JOIN bas_company_info bci ON bci.id = hc.prov_id
WHERE hc.prov_id IS NOT NULL AND TRIM(hc.prov_id) <> ''
ORDER BY bci.cname, hc.prov_id`

func (s *Service) Suppliers(ctx context.Context) ([]Supplier, error) {
	return s.listSuppliers(ctx, supplierSQL)
}

func (s *Service) LogisticsSuppliers(ctx context.Context) ([]Supplier, error) {
	return s.listSuppliers(ctx, `SELECT DISTINCT c.id, COALESCE(b.cname, '') AS name
FROM lmm_bas_company_info c
JOIN bas_company_info b ON b.id = c.id
WHERE b.status = 1
ORDER BY name, c.id`)
}

func (s *Service) StockClassificationSuppliers(ctx context.Context) ([]Supplier, error) {
	return s.listSuppliers(ctx, `SELECT DISTINCT hob.prov_id, hob.prov_name
FROM hos_out_balance hob
WHERE hob.prov_id <> '' AND hob.prov_name <> ''`)
}

func (s *Service) listSuppliers(ctx context.Context, query string) ([]Supplier, error) {
	ctx, cancel := context.WithTimeout(ctx, s.QueryTimeout)
	defer cancel()
	result := []Supplier{}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, query)
	if e != nil {
		return nil, e
	}
	for rows.Next() {
		var supplier Supplier
		if e = rows.Scan(&supplier.ID, &supplier.Name); e != nil {
			rows.Close()
			return nil, e
		}
		result = append(result, supplier)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	return result, nil
}
