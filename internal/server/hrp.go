package server

import (
	"strconv"
	"strings"
	"time"
)

type soapColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

func hrpInterface(id, name, dateKind string, columns []soapColumn) soapInterface {
	fields := []soapField{}
	if dateKind != "" {
		fields = []soapField{
			{Key: "start_date", Label: dateKind + "开始日期", Type: "date", Required: true},
			{Key: "end_date", Label: dateKind + "结束日期", Type: "date", Required: true},
		}
	}
	return soapInterface{
		ID: id, Label: "HRP " + name + "（" + id + "）", HRP: true,
		Fields: fields, Columns: columns,
	}
}

// 衡阳市中心医院 SPD-用友HRP接口方案 v260513，按各接口的返回字段顺序排列。
var hrpInterfaces = []soapInterface{
	hrpInterface("goodsDict", "耗材资料", "", []soapColumn{
		{"Code", "物料编码"},
		{"name", "物料名称"},
		{"materialspec", "规格"},
		{"materialtype", "型号"},
		{"pk_measdoc", "单位"},
		{"asisunit_name", "辅单位"},
		{"measrate", "换算率"},
		{"pk_marbasclass_code", "物资类别编码"},
		{"pk_marbasclass", "物资类别名称"},
		{"def1", "厂商"},
		{"costprice", "采购价(单价)"},
		{"pk_cumandoc", "供应商"},
		{"abctype", "管理分类"},
		{"safetystocknum", "安全库存"},
		{"lowstocknum", "最低库存"},
		{"maxstornum", "最高库存"},
		{"sdate", "启用日期"},
		{"edate", "停用日期"},
		{"wholemanaflag", "是否批次管理"},
		{"qualitymanflag", "是否保质期管理"},
		{"qualityunit", "保质期单位"},
		{"qualitynum", "保质期"},
		{"productregister", "证件号码"},
		{"pk_brand", "品牌"},
		{"materialshortname", "别名"},
		{"isprimarybarcode", "是否条码管理"},
		{"charge", "是否收费"},
		{"prupose", "材料用途"},
		{"highvalue", "是否高值"},
		{"creator", "操作员"},
		{"def14", "合同编号"},
		{"modifiedtime", "修改日期"},
		{"def2", "中标编码分类"},
		{"def3", "中标编码"},
		{"def4", "中标分类"},
		{"def11", "国家医保编码20位"},
		{"def12", "国家医保编码27位流水"},
		{"def8", "商品消耗模式"},
		{"def13", "UDI码"},
		{"materialbarcode", "品种条码"},
	}),
	hrpInterface("madeDict", "厂家资料", "", []soapColumn{
		{"CODE", "厂家编码"},
		{"NAME", "厂家名称"},
		{"creationtime", "创建日期"},
		{"modifiedtime", "最后修改时间"},
	}),
	hrpInterface("provDict", "供应商资料", "", []soapColumn{
		{"code", "供应商编码"},
		{"name", "供应商名称"},
		{"corpadress", "供应商地址"},
		{"pk_linnkman", "联系人"},
		{"phone", "联系电话"},
		{"pk_bankdoc", "开户行"},
		{"accnum", "开户行帐号"},
		{"creationtime", "创建日期"},
		{"modifiedtime", "修改日期"},
		{"enablestate", "启用状态"},
	}),
	hrpInterface("deptDict", "科室资料", "", []soapColumn{
		{"code", "科室编码"},
		{"name", "科室名称"},
		{"enablestate", "是否停用"},
		{"creationtime", "创建日期"},
		{"modifiedtime", "修改日期"},
		{"pk_org", "所属组织"},
	}),
	hrpInterface("settleDetail", "结算明细", "记账", []soapColumn{
		{"viewhigh_consume_settle_id", "结算明细单号"},
		{"goods_opcode", "商品编码"},
		{"goods_name", "商品名称"},
		{"goods_desc", "商品规格"},
		{"LMCLBM", "联盟采购编码"},
		{"LMCLMC", "联盟采购名称"},
		{"case_nbr", "定数标签条码"},
		{"qty", "数量"},
		{"price", "单价"},
		{"amount_money", "金额"},
		{"TAX", "税率"},
		{"TAX_AMOUNTS", "税额"},
		{"LOT_NO", "批号"},
		{"STORE", "仓库"},
		{"EXPIRE_DATE", "效期"},
		{"WHS_ID", "科室编码"},
		{"WHS_NAME", "科室名称"},
		{"VENDER_CODE", "供应商编码"},
		{"vender_name", "供应商名称"},
		{"CODE", "厂家编码"},
		{"NAME", "厂家名称"},
		{"is_zg", "是否高值"},
		{"YQDM", "院区代码"},
		{"PATIENT_NO", "病人id"},
		{"PATIENT_NAME", "病人名称"},
		{"JSYF", "结算月份"},
		{"MAKE_DATE", "制单日期"},
		{"check_date", "确认日期"},
		{"TS", "用友发送日期"},
		{"issendb2b", "是否发送B2B"},
		{"SEND_DATE", "B2B 发送日期"},
		{"res_field1", "入库单号"},
		{"RES_FIELD2", "是否收费"},
		{"RES_FIELD3", "是否带量"},
		{"RES_FIELD4", "备用字段4"},
		{"RES_FIELD5", "备用字段5"},
		{"RES_FIELD6", "备用字段6"},
	}),
	hrpInterface("invoiceMain", "发票主表", "收票", []soapColumn{
		{"PK_INVOICE", "发票主键"},
		{"FPHM", "发票号码"},
		{"FPDM", "发票代码"},
		{"KPRG", "开票日期"},
		{"JSYF", "结算月份"},
		{"SPRQ", "收票日期"},
		{"VENDER_CODE", "供应商编码"},
		{"VENDER_NAME", "供应商名称"},
		{"FPJE", "发票金额(价税合计)"},
		{"SQJE", "税前金额"},
		{"SE", "税额"},
		{"RES_FIELD4", "发票及发票耗材清单附件URL"},
		{"RES_FIELD5", "备用字段5"},
		{"RES_FIELD6", "备用字段6"},
	}),
	hrpInterface("invoiceDetail", "发票明细", "收票", []soapColumn{
		{"PK_INVOICE_B", "发票明细主键"},
		{"PK_INVOICE", "发票主键"},
		{"VIEWHIGH_CONSUME_SETTLE_ID", "结算明细单号"},
		{"GOODS_OPCODE", "商品编码"},
		{"GOODS_NAME", "产品名称"},
		{"SPECS", "规格型号"},
		{"UNIT", "单位"},
		{"QUANTITY", "数量"},
		{"UNIT_PRICE", "单价"},
		{"AMOUNTS", "金额"},
		{"TAX", "税率"},
		{"TAX_AMOUNTS", "税额"},
		{"code", "厂家编码"},
		{"NAME", "厂家名称"},
		{"RES_FIELD4", "备用字段4"},
		{"RES_FIELD5", "备用字段5"},
		{"RES_FIELD6", "备用字段6"},
	}),
}

// The document uses both spaces and underscores, and the service varies the case of field names.
func hrpKey(key string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		switch r {
		case ' ', '_', '`':
			return -1
		}
		return r
	}, key))
}

// The deployed invoiceDetail payload includes both "name" (product) and "NAME" (manufacturer).
func invoiceDetailKey(raw, normalized string) string {
	if raw == "name" {
		return "GOODSNAME"
	}
	switch normalized {
	case "PRICE":
		return "UNITPRICE"
	case "MFRSID":
		return "CODE"
	default:
		return normalized
	}
}

func hrpValue(key, value string) string {
	layout := time.DateTime
	switch key {
	case "ENABLESTATE":
		switch value {
		case "1":
			return "未启用"
		case "2":
			return "已启用"
		case "3":
			return "已停用"
		}
		return value
	case "STORE":
		switch value {
		case "0":
			return "耗材"
		case "1":
			return "后勤物资"
		}
		return value
	case "ISZG", "ISSENDB2B", "RESFIELD2", "RESFIELD3", "WHOLEMANAFLAG", "QUALITYMANFLAG", "ISPRIMARYBARCODE", "CHARGE", "HIGHVALUE":
		switch strings.ToLower(value) {
		case "true", "1":
			return "是"
		case "false", "0":
			return "否"
		}
		return value
	case "SDATE", "EDATE", "CREATIONTIME", "MODIFIEDTIME", "MAKEDATE", "CHECKDATE", "TS", "SENDDATE", "EXPIREDATE":
	case "KPRG", "SPRQ":
		layout = time.DateOnly
	case "JSYF":
		// A settlement month may already be YYYYMM or a list of months.
		if month, err := time.Parse("200601", value); err == nil {
			return month.Format("2006-01")
		}
		if len(value) != 13 {
			return value
		}
		layout = "2006-01"
	default:
		return value
	}
	ms, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return value
	}
	return time.UnixMilli(ms).UTC().Format(layout)
}
