package server

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
	"time"
)

type deductionItem struct {
	levelAdjustment
	Expiry  string `json:"expiry"`
	Package string `json:"package"`
	Deduct  string `json:"deduct"`
}

type deductionPlan struct {
	Total     string          `json:"total"`
	Remaining string          `json:"remaining"`
	Items     []deductionItem `json:"items"`
}

// Include negative balances in the department total, but only draw from positive packages.
func planLevelDeduction(page levelAdjustPage, amount string) (deductionPlan, error) {
	var plan deductionPlan
	need, ok := new(big.Rat).SetString(amount)
	if !ok || need.Sign() >= 0 {
		return plan, fmt.Errorf("减除数量必须为负数")
	}
	need.Neg(need)
	total := new(big.Rat)
	var candidates []deductionItem
	for _, row := range page.Rows {
		raw := epcText(row, "qty")
		qty, ok := new(big.Rat).SetString(raw)
		if !ok {
			return plan, fmt.Errorf("原站库存数无效，无法计算减除数量")
		}
		total.Add(total, qty)
		if qty.Sign() <= 0 {
			continue
		}
		expiry := epcText(row, "expdtEndDate")
		if len(expiry) > 10 {
			expiry = expiry[:10]
		}
		if _, err := time.Parse(time.DateOnly, expiry); expiry != "" && err != nil {
			return plan, fmt.Errorf("原站效期格式无效，请核对")
		}
		candidates = append(candidates, deductionItem{
			levelAdjustment: levelAdjustment{ID: epcText(row, "id"), Version: epcText(row, "version"), Qty: raw, Remark: "按效期减除 " + amount},
			Expiry:          expiry, Package: epcText(row, "pkgId", "uniqueCode", "batchCode"),
		})
	}
	if total.Cmp(need) < 0 {
		return plan, fmt.Errorf("该科室此物资库存合计 %s，数量不足，无法减除 %s", total.FloatString(2), need.FloatString(2))
	}
	plan.Total = total.FloatString(2)
	plan.Remaining = new(big.Rat).Sub(total, need).FloatString(2)
	slices.SortFunc(candidates, func(a, b deductionItem) int {
		if a.Expiry == "" && b.Expiry != "" {
			return 1
		}
		if a.Expiry != "" && b.Expiry == "" {
			return -1
		}
		return cmp.Or(cmp.Compare(a.Expiry, b.Expiry), cmp.Compare(a.ID, b.ID))
	})
	for _, item := range candidates {
		qty, _ := new(big.Rat).SetString(item.Qty)
		take := qty
		if need.Cmp(qty) < 0 {
			take = need
		}
		item.Deduct = take.FloatString(2)
		item.Actual = new(big.Rat).Sub(qty, take).FloatString(2)
		plan.Items = append(plan.Items, item)
		need.Sub(need, take)
		if need.Sign() == 0 {
			break
		}
	}
	return plan, nil
}
