package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

type catalogQuote struct {
	SupplierID string `json:"supplier_id"`
	Name       string `json:"name"`
	Price      string `json:"price"`
	Default    bool   `json:"is_default"`
}

type catalogEdit struct {
	Manufacturer string         `json:"manufacturer,omitempty"`
	Revision     string         `json:"revision"`
	Kind         string         `json:"kind"`
	Name         string         `json:"name"`
	Spec         string         `json:"spec"`
	Unit         string         `json:"unit"`
	Brand        string         `json:"brand"`
	Remark       string         `json:"remark"`
	Quotes       []catalogQuote `json:"quotes"`
}

// Keep SPD's original objects on the server. Only editable values come from
// the dialog. This retains the goods and link versions and all hidden fields.
type catalogRecord map[string]any

func (r catalogRecord) text(key string) string {
	if r[key] == nil {
		return ""
	}
	return fmt.Sprint(r[key])
}

type catalogSource struct {
	Goods    catalogRecord
	Links    map[string]catalogRecord
	KindPath []string
}

func (s *Server) readCatalogSource(ctx context.Context, login *spd.Session, hosID, id string) (catalogSource, error) {
	var src catalogSource
	read := func(path string, payload, target any) error {
		method := http.MethodPost
		if payload == nil {
			method = http.MethodGet
		}
		result, err := s.SPD.DoJSON(ctx, login, method, "/lmmService/"+path, payload)
		if err != nil {
			return err
		}
		if strings.Trim(string(result["code"]), `"`) != "0" {
			return errors.New("原站读取后勤物资失败")
		}
		dec := json.NewDecoder(bytes.NewReader(result["data"]))
		dec.UseNumber()
		return dec.Decode(target)
	}
	// The original directory searches by substring. Only accept the exact ID.
	for page := 1; src.Goods == nil; page++ {
		var list struct {
			Data  []catalogRecord
			Total json.Number
		}
		err := read("lmmGoodsInfo/queryAllByLimit", map[string]any{
			"orderBy": "", "page": page, "rows": 20, "queryObject": map[string]string{"goodsName": id, "kind": "SPD"},
		}, &list)
		if err != nil {
			return src, err
		}
		for _, g := range list.Data {
			if g.text("id") == id && g.text("hosId") == hosID {
				src.Goods = g
				break
			}
		}
		total, _ := list.Total.Int64()
		if src.Goods == nil && (len(list.Data) == 0 || int64(page*20) >= total) {
			return src, errors.New("物资不存在")
		}
	}
	var links []catalogRecord
	if err := read("lmmProvGoods/queryAll", map[string]string{"goodsId": id}, &links); err != nil {
		return src, err
	}
	if links == nil {
		return src, errors.New("供应商列表缺失")
	}
	src.Links = make(map[string]catalogRecord, len(links))
	for _, link := range links {
		key := link.text("provId")
		if key == "" || link.text("id") == "" || link.text("goodsId") != id || link.text("hosId") != hosID || src.Links[key] != nil {
			return src, errors.New("供应商关联异常")
		}
		src.Links[key] = link
	}
	err := read("lmmGoodsInfo/queryGoodKindById/"+url.PathEscape(id), nil, &src.KindPath)
	return src, err
}

func (src catalogSource) draft() catalogEdit {
	g := src.Goods
	raw, _ := json.Marshal(src)
	edit := catalogEdit{Revision: fmt.Sprintf("%x", sha256.Sum256(raw)), Name: g.text("goodsName"), Spec: g.text("goodsGg"), Unit: g.text("unit"),
		Brand: g.text("brand"), Remark: g.text("remark"), Quotes: []catalogQuote{}}
	if n := len(src.KindPath); n > 0 {
		edit.Kind = src.KindPath[n-1]
	}
	for id, q := range src.Links {
		edit.Quotes = append(edit.Quotes, catalogQuote{SupplierID: id, Name: q.text("provName"), Price: q.text("price"), Default: q.text("isDefault") == "1"})
	}
	slices.SortFunc(edit.Quotes, func(a, b catalogQuote) int {
		if a.Default != b.Default {
			if a.Default {
				return -1
			}
			return 1
		}
		return strings.Compare(a.SupplierID, b.SupplierID)
	})
	return edit
}

var quotePrice = regexp.MustCompile(`^(?:(?:0|[1-9][0-9]{0,8})(?:\.[0-9]{1,4})?|1000000000(?:\.0{1,4})?)$`)

func (edit catalogEdit) validate() error {
	for _, v := range []string{edit.Name, edit.Spec, edit.Unit, edit.Kind} {
		if strings.TrimSpace(v) == "" {
			return errors.New("请填写物资分类、名称、规格和单位")
		}
	}
	if utf8.RuneCountInString(edit.Name) > 500 || utf8.RuneCountInString(edit.Spec) > 500 || utf8.RuneCountInString(edit.Unit) > 36 ||
		utf8.RuneCountInString(edit.Brand) > 128 || utf8.RuneCountInString(edit.Remark) > 255 {
		return errors.New("物资字段超过允许长度")
	}
	if edit.Quotes == nil {
		return errors.New("物资编辑数据不完整，请重新打开")
	}
	seen := map[string]bool{}
	hasDefault := false
	for _, q := range edit.Quotes {
		if q.SupplierID == "" || seen[q.SupplierID] {
			return errors.New("供应商为空或重复")
		}
		seen[q.SupplierID] = true
		if !quotePrice.MatchString(q.Price) {
			return errors.New("报价须在 0 至 1000000000 之间，最多四位小数")
		}
		if q.Default && hasDefault {
			return errors.New("只能设置一个默认供应商")
		}
		hasDefault = hasDefault || q.Default
	}
	return nil
}

func catalogKindPath(id string, kinds []logisticsKind) ([]string, error) {
	parents := map[string]string{}
	for _, k := range kinds {
		if k.Parent == id {
			return nil, errors.New("请选择末级物资分类")
		}
		parents[k.ID] = k.Parent
	}
	var path []string
	for id != "" {
		parent, ok := parents[id]
		if !ok || len(path) >= len(kinds) {
			return nil, errors.New("物资分类已失效，请刷新后重试")
		}
		path = append(path, id)
		id = parent
	}
	slices.Reverse(path)
	return path, nil
}

func (src catalogSource) update(edit catalogEdit, kinds []logisticsKind, suppliers []materials.Supplier) (catalogRecord, error) {
	path, err := catalogKindPath(edit.Kind, kinds)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, s := range suppliers {
		names[s.ID] = s.Name
	}
	links := make([]catalogRecord, 0, len(edit.Quotes))
	for _, q := range edit.Quotes {
		link := src.Links[q.SupplierID]
		if link == nil {
			name, ok := names[q.SupplierID]
			if !ok {
				return nil, errors.New("新增供应商已不可用，请重新选择")
			}
			link = catalogRecord{"id": "", "provId": q.SupplierID, "provName": name}
		}
		link["price"] = json.Number(q.Price)
		link["isDefault"] = 0
		if q.Default {
			link["isDefault"] = 1
		}
		links = append(links, link)
	}
	g := src.Goods
	g["goodsKinds"], g["goodsKind"] = path, edit.Kind
	g["goodsName"], g["goodsGg"], g["unit"] = edit.Name, edit.Spec, edit.Unit
	if edit.Brand != g.text("brand") {
		g["brand"] = edit.Brand
	}
	if edit.Remark != g.text("remark") {
		g["remark"] = edit.Remark
	}
	g["lmmProvGoods"] = links
	return g, nil
}

func (s *Server) editCatalog(w http.ResponseWriter, r *http.Request, login *spd.Session, service *materials.Service, hosID, id string) {
	fail := func(status int, message string) { respond(w, status, map[string]string{"message": message}) }
	creating := id == "" && r.Method == http.MethodPost && r.URL.Path == catalogInsertPath
	if !creating && (utf8.RuneCountInString(id) > 36 || strings.TrimSpace(id) == "" || strings.ContainsAny(id, "/\\") || id == "." || id == "..") {
		fail(400, "无效物资编号")
		return
	}
	var edit catalogEdit
	if r.Method == http.MethodPost {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&edit) != nil || decoder.Decode(new(any)) != io.EOF {
			fail(400, "物资编辑数据格式无效")
			return
		}
		if creating && (edit.Revision != "" || edit.Brand != "" || edit.Remark != "" || len(edit.Quotes) == 0) {
			fail(400, "新增物资请填写供应商及价格，且不要提交编辑字段")
			return
		}
		if !creating && (edit.Revision == "" || edit.Manufacturer != "") {
			fail(400, "物资编辑数据异常，请重新打开")
			return
		}
		if err := edit.validate(); err != nil {
			fail(400, err.Error())
			return
		}
	}
	var src catalogSource
	endpoint := "/lmmService/lmmGoodsInfo/update"
	if creating {
		endpoint = "/lmmService/lmmGoodsInfo/insert"
		src.Goods = catalogRecord{"id": "", "mfrsName": edit.Manufacturer, "made": "", "erpCode": "", "remark": "",
			"stocUpper": "", "stocLower": "", "shelfCodes": []string{}, "lmmProvGoodsList": []catalogRecord{}}
	} else {
		var err error
		src, err = s.readCatalogSource(r.Context(), login, hosID, id)
		if err != nil {
			fail(502, "无法读取完整物资资料，请刷新后重试")
			return
		}
		current := src.draft()
		if r.Method != http.MethodPost {
			respond(w, 200, current)
			return
		}
		if current.Revision != edit.Revision {
			fail(409, "物资资料或供应商已变化，请重新打开编辑")
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	kinds, err := readLogisticsKinds(ctx, service.DB, hosID)
	if err != nil {
		fail(503, "无法核对物资分类，请重试")
		return
	}
	var suppliers []materials.Supplier
	for _, q := range edit.Quotes {
		if src.Links[q.SupplierID] == nil {
			suppliers, err = service.LogisticsSuppliers(ctx)
			if err != nil {
				fail(503, "无法核对新增供应商，请重试")
				return
			}
			break
		}
	}
	payload, err := src.update(edit, kinds, suppliers)
	if err != nil {
		fail(400, err.Error())
		return
	}
	result, err := s.SPD.DoJSON(r.Context(), login, http.MethodPost, endpoint, payload)
	catalogWriteResult(w, result, err)
}
