package server

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"time"

	"nimaime/spdhelper/internal/materials"
)

//go:embed stock_classification.sql
var stockClassificationSQL string

type classificationColumn struct {
	name  string
	order string
	rank  int
}

type stockClassificationResult struct {
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Total   []string   `json:"total"`
}

func readStockClassification(ctx context.Context, db stockQuerier, month, supplier string) (stockClassificationResult, error) {
	var supplierParam any
	if supplier != "" {
		supplierParam = supplier
	}
	args := make([]any, 0, 15)
	for range 5 {
		args = append(args, month, supplierParam, supplierParam)
	}
	rows, err := db.QueryContext(ctx, stockClassificationSQL, args...)
	if err != nil {
		return stockClassificationResult{}, err
	}
	defer rows.Close()

	var providers []string
	bySupplier := make(map[string]map[classificationColumn]*big.Rat)
	totals := make(map[classificationColumn]*big.Rat)
	for rows.Next() {
		var provider, rawAmount string
		var column classificationColumn
		if err := rows.Scan(&provider, &column.name, &column.order, &rawAmount, &column.rank); err != nil {
			return stockClassificationResult{}, err
		}
		amount, ok := new(big.Rat).SetString(rawAmount)
		if !ok {
			return stockClassificationResult{}, fmt.Errorf("invalid settlement amount %q", rawAmount)
		}
		cells, exists := bySupplier[provider]
		if !exists {
			providers = append(providers, provider)
			cells = make(map[classificationColumn]*big.Rat)
			bySupplier[provider] = cells
		}
		if cells[column] == nil {
			cells[column] = new(big.Rat)
		}
		if totals[column] == nil {
			totals[column] = new(big.Rat)
		}
		cells[column].Add(cells[column], amount)
	}
	if err := rows.Err(); err != nil {
		return stockClassificationResult{}, err
	}

	result := stockClassificationResult{Columns: []string{"供应商"}, Rows: [][]string{}, Total: []string{}}
	if len(providers) == 0 {
		result.Columns = append(result.Columns, "")
		result.Total = []string{"合计", "0.0"}
		return result, nil
	}
	columns := make([]classificationColumn, 0, len(totals))
	for column := range totals {
		columns = append(columns, column)
	}
	slices.SortFunc(columns, func(a, b classificationColumn) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.order, b.order), cmp.Compare(a.name, b.name))
	})
	for _, column := range columns {
		result.Columns = append(result.Columns, column.name)
	}
	for _, provider := range providers {
		cells := bySupplier[provider]
		row := classificationAmounts(provider, columns, cells)
		result.Rows = append(result.Rows, row)
		// The report totals the displayed, two-decimal supplier amounts.
		for i, column := range columns {
			if cells[column] != nil {
				rounded, _ := new(big.Rat).SetString(row[i+1])
				totals[column].Add(totals[column], rounded)
			}
		}
	}
	result.Total = classificationAmounts("合计", columns, totals)
	return result, nil
}

func classificationAmounts(label string, columns []classificationColumn, amounts map[classificationColumn]*big.Rat) []string {
	values := make([]string, 1, len(columns)+1)
	values[0] = label
	for _, column := range columns {
		value := "0.0"
		if amount := amounts[column]; amount != nil {
			value = amount.FloatString(2)
		}
		values = append(values, value)
	}
	return values
}

func (s *Server) stockClassification(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	var filters struct {
		Month    string `json:"month"`
		Supplier string `json:"supplier_id"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	if err := decoder.Decode(&filters); err != nil {
		respond(w, http.StatusBadRequest, map[string]string{"message": "查询参数无效"})
		return
	}
	month, err := time.Parse("2006-01", filters.Month)
	if err != nil || month.Year() < 1 || len(filters.Supplier) > 128 {
		respond(w, http.StatusBadRequest, map[string]string{"message": "请选择有效的结算月份和供应商"})
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok {
		s.stockClassificationError(w, nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	result, err := readStockClassification(ctx, service.DB, month.Format("200601"), strings.TrimSpace(filters.Supplier))
	if err != nil {
		s.stockClassificationError(w, err)
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Server) stockClassificationSuppliers(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok {
		s.stockClassificationError(w, nil)
		return
	}
	suppliers, err := service.StockClassificationSuppliers(r.Context())
	if err != nil {
		s.stockClassificationError(w, err)
		return
	}
	respond(w, http.StatusOK, map[string]any{"suppliers": suppliers})
}

func (s *Server) stockClassificationError(w http.ResponseWriter, err error) {
	if err != nil {
		log.Printf("物资入库分类汇总三查询失败 (%T): %v", err, err)
	}
	respond(w, http.StatusServiceUnavailable, map[string]string{"message": "报表查询失败，请稍后重试"})
}
