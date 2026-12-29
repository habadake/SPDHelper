package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"nimaime/spdhelper/internal/spd"
)

type staffForm struct {
	Code     string `json:"userCode"`
	Name     string `json:"ename"`
	Job      string `json:"job"`
	BranchID string `json:"branchId"`
	OrgID    string `json:"orgId"`
	Tel      string `json:"tel"`
	Email    string `json:"email"`
	ERPCode  string `json:"erpCode"`
	SCMCode  string `json:"scmCode"`
	QQ       string `json:"qq"`
	Ordinal  *int   `json:"ordinal"`
	Remark   string `json:"others"`
	Status   string `json:"status"`
}

type staffFormInput struct {
	staffForm
	UserID      string  `json:"userId"`
	SourceOrgID string  `json:"sourceOrgId"`
	UserAddress *string `json:"userAddress"`
}

type staffOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type staffBranch struct {
	staffOption
	Departments []staffOption `json:"departments"`
}

type staffOrgNode struct {
	ID       string         `json:"id"`
	Label    string         `json:"label"`
	Children []staffOrgNode `json:"children"`
}

type staffAddresses struct {
	Options []struct {
		ID      string      `json:"id"`
		Address string      `json:"address"`
		Count   json.Number `json:"countJob"`
	} `json:"addressList"`
	Selected string          `json:"userAddress"`
	OrgImage json.RawMessage `json:"orgUrlimg"`
}

var staffAccountPattern = regexp.MustCompile(`^[A-Za-z0-9_]{2,20}$`)

func (s *Server) staffRequest(ctx context.Context, login *spd.Session, path string, input, output any) error {
	result, err := s.SPD.DoJSON(ctx, login, http.MethodPost, path, input)
	if err != nil || len(result["code"]) == 0 {
		return errors.New("原站请求结果未确认，请在原站核对")
	}
	if strings.Trim(string(result["code"]), `"`) != "0" {
		var detail struct {
			Fields []struct{ Message string } `json:"fieldErrors"`
		}
		if json.Unmarshal(result["validateErrors"], &detail) == nil && len(detail.Fields) > 0 && detail.Fields[0].Message != "" {
			return errors.New(detail.Fields[0].Message)
		}
		var message string
		if json.Unmarshal(result["msg"], &message) == nil && message != "" {
			return errors.New(message)
		}
		return errors.New("原站拒绝操作")
	}
	if output != nil {
		return json.Unmarshal(result["data"], output)
	}
	return nil
}

func (s *Server) staffBranches(ctx context.Context, login *spd.Session, corpID string) ([]staffBranch, error) {
	var tree staffOrgNode
	if err := s.staffRequest(ctx, login, "/platformService/sys/org/getBranchOrgsByUnitAndUser", map[string]string{"corpId": corpID}, &tree); err != nil {
		return nil, errors.New("读取原站科室目录失败")
	}
	var list struct {
		Branches []staffOption `json:"data"`
	}
	query := map[string]any{"queryObject": map[string]string{"hosId": corpID}}
	if err := s.staffRequest(ctx, login, "/spdHERPService/hosBranchMgr/branchInfo/queryHosBranchList", query, &list); err != nil {
		return nil, errors.New("读取原站院区列表失败")
	}
	directory := map[string][]staffOption{}
	var collect func([]staffOrgNode, *[]staffOption)
	collect = func(nodes []staffOrgNode, departments *[]staffOption) {
		for _, node := range nodes {
			if node.ID != "" {
				*departments = append(*departments, staffOption{node.ID, node.Label})
			}
			collect(node.Children, departments)
		}
	}
	for _, corporation := range tree.Children {
		for _, node := range corporation.Children {
			var departments []staffOption
			collect(node.Children, &departments)
			directory[node.ID] = departments
		}
	}
	branches := []staffBranch{}
	for _, branch := range list.Branches {
		if departments := directory[branch.ID]; branch.ID != "" && len(departments) > 0 {
			branches = append(branches, staffBranch{branch, departments})
		}
	}
	return branches, nil
}

func hasStaffDepartment(branches []staffBranch, branchID, orgID string) bool {
	for _, branch := range branches {
		if branchID != "" && branch.ID != branchID {
			continue
		}
		for _, department := range branch.Departments {
			if department.ID == orgID {
				return true
			}
		}
	}
	return false
}

func (s *Server) readStaffAddresses(ctx context.Context, login *spd.Session, orgID, userID string) (staffAddresses, error) {
	addresses := staffAddresses{}
	input := map[string]string{"deptId": orgID}
	if userID != "" {
		input["userId"] = userID
	}
	err := s.staffRequest(ctx, login, "/spdHERPService/deptMgr/receiveAddr/getReceiveUserAddressList", input, &addresses)
	return addresses, err
}

func (s *Server) staffEditor(w http.ResponseWriter, r *http.Request, login *spd.Session, corpID, operatorOrg string, crossDepartment bool, config map[string]string) {
	ctx := r.Context()
	fail := func(status int, msg string) { respond(w, status, map[string]string{"message": msg}) }
	query := r.URL.Query()
	saving := r.Method == http.MethodPost
	addressOnly := r.URL.Path == "/api/department-staff/addresses"
	target := staffTarget{query.Get("userId"), query.Get("userCode"), query.Get("orgId")}
	var input staffFormInput
	if saving {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		dec.DisallowUnknownFields()
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
			fail(400, "人员资料参数无效")
			return
		}
		target = staffTarget{input.UserID, input.Code, input.SourceOrgID}
	}
	editing := target.UserID != ""
	if !crossDepartment && ((!editing && !addressOnly) || target.OrgID != operatorOrg || saving && input.OrgID != operatorOrg) {
		fail(403, "无法新增人员或操作其他科室")
		return
	}
	var current staffMember
	oldForm := staffForm{Status: "1"}
	if editing {
		if target.OrgID == "" || target.Code == "" {
			fail(400, "人员标识不完整")
			return
		}
		rows, err := s.staffList(ctx, login, &target.OrgID)
		if err != nil {
			fail(502, err.Error())
			return
		}
		for _, member := range rows {
			if member.UserID == target.UserID && member.Code == target.Code && member.OrgID == target.OrgID {
				current = member
				break
			}
		}
		if current.UserID == "" {
			fail(409, "人员不在当前可管理范围内或账号已变更，请刷新核对")
			return
		}
		if json.Unmarshal(current.source, &oldForm) != nil {
			fail(502, "读取原站人员资料失败")
			return
		}
	}
	sameDepartment := editing && input.OrgID == oldForm.OrgID && input.BranchID == oldForm.BranchID
	var branches []staffBranch
	var err error
	if addressOnly && !editing || !addressOnly && (!saving || !sameDepartment) {
		branches, err = s.staffBranches(ctx, login, corpID)
		if err != nil {
			fail(502, err.Error())
			return
		}
	}
	if addressOnly {
		if !editing && !hasStaffDepartment(branches, "", target.OrgID) {
			fail(403, "科室不在当前可管理范围内")
			return
		}
		addresses, err := s.readStaffAddresses(ctx, login, target.OrgID, current.UserID)
		if err != nil {
			fail(502, "读取原站收货地址失败")
			return
		}
		respond(w, 200, map[string]any{"options": addresses.Options, "selected": addresses.Selected})
		return
	}
	minCodeLength := 6
	if config["checkPassword"] == "true" {
		minCodeLength = 2
	}
	if !saving {
		if !crossDepartment {
			ownBranch := []staffBranch{}
			for _, branch := range branches {
				if branch.ID == oldForm.BranchID {
					ownBranch = append(ownBranch, staffBranch{branch.staffOption, []staffOption{{current.OrgID, current.OrgName}}})
					break
				}
			}
			branches = ownBranch
		}
		respond(w, 200, map[string]any{"form": oldForm, "branches": branches, "canTransfer": crossDepartment, "minCodeLength": minCodeLength})
		return
	}
	if !editing && (len(input.Code) < minCodeLength || !staffAccountPattern.MatchString(input.Code)) {
		fail(400, "账号长度或格式不符合原站要求")
		return
	}
	if input.BranchID == "" || input.OrgID == "" || input.Status != "1" && input.Status != "0" ||
		input.Ordinal != nil && (*input.Ordinal < 1 || *input.Ordinal > 100) && (!editing || oldForm.Ordinal == nil || *input.Ordinal != *oldForm.Ordinal) {
		fail(400, "请检查院区、所属科室、状态和显示排序")
		return
	}
	if !sameDepartment && (!crossDepartment || !hasStaffDepartment(branches, input.BranchID, input.OrgID)) {
		fail(403, "目标院区或科室不在当前可管理范围内")
		return
	}
	checkDirector := config["isHbszyy"] == "true" && input.Job == "主任" && (!sameDepartment || oldForm.Job != "主任")
	var addresses staffAddresses
	if input.UserAddress != nil || checkDirector {
		userID := ""
		if sameDepartment {
			userID = current.UserID
		}
		addresses, err = s.readStaffAddresses(ctx, login, input.OrgID, userID)
		if err != nil {
			fail(502, "核对原站收货地址及职务失败")
			return
		}
		for _, address := range addresses.Options {
			if count, _ := address.Count.Int64(); checkDirector && count >= 1 {
				fail(409, "科室主任已存在")
				return
			}
		}
		if input.UserAddress != nil && *input.UserAddress != "" {
			valid := *input.UserAddress == addresses.Selected
			for _, address := range addresses.Options {
				valid = valid || address.ID == *input.UserAddress
			}
			if !valid {
				fail(409, "收货地址不属于所选科室，请重新选择")
				return
			}
		}
	}
	warning, err := s.saveStaff(ctx, login, current, input, addresses)
	if err != nil {
		fail(502, err.Error())
		return
	}
	respond(w, 200, map[string]string{"warning": warning})
}

func (s *Server) saveStaff(ctx context.Context, login *spd.Session, current staffMember, input staffFormInput, addresses staffAddresses) (string, error) {
	var payload map[string]any
	action := "insert"
	if current.UserID != "" {
		action = "update"
		dec := json.NewDecoder(bytes.NewReader(current.source))
		dec.UseNumber()
		if dec.Decode(&payload) != nil {
			return "", errors.New("无法核对原站人员资料")
		}
	} else {
		payload = map[string]any{"kind": "1", "orgCode": nil}
	}
	payload["userCode"], payload["ename"], payload["job"] = input.Code, input.Name, input.Job
	payload["branchId"], payload["orgId"] = input.BranchID, input.OrgID
	payload["tel"], payload["email"], payload["erpCode"], payload["scmCode"] = input.Tel, input.Email, input.ERPCode, input.SCMCode
	payload["qq"], payload["ordinal"], payload["others"], payload["status"] = input.QQ, input.Ordinal, input.Remark, input.Status
	if input.UserAddress != nil {
		payload["userAddress"] = *input.UserAddress
		if len(addresses.OrgImage) > 0 {
			payload["orgUrlimg"] = addresses.OrgImage
		}
	}
	if err := s.staffRequest(ctx, login, "/platformService/sys/user/"+action, payload, nil); err != nil {
		return "", err
	}
	if input.UserAddress == nil || *input.UserAddress == addresses.Selected && current.OrgID == input.OrgID ||
		current.UserID == "" && *input.UserAddress == "" {
		return "", nil
	}
	userID := current.UserID
	if userID == "" {
		rows, err := s.staffList(ctx, login, &input.OrgID)
		if err == nil {
			for _, member := range rows {
				if member.Code == input.Code {
					if userID != "" {
						userID = ""
						break
					}
					userID = member.UserID
				}
			}
		}
	}
	address := map[string]string{"userId": userID, "deptId": input.OrgID, "addressId": *input.UserAddress}
	if userID == "" || s.staffRequest(ctx, login, "/spdHERPService/deptMgr/receiveAddr/saveUserAddressId", address, nil) != nil {
		return "人员资料已保存，收货地址同步未确认，请在原站核对。", nil
	}
	return "", nil
}
