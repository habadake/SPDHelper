package spd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// ImportBranchGoods submits the original branchGoodsMaintain action for the account's default branch.
func (c *Client) ImportBranchGoods(ctx context.Context, username string) error {
	login, err := c.AccountSession(ctx, username)
	if err != nil {
		return fmt.Errorf("无法获取导入账号会话，请确认已用该账号登录助手：%w", err)
	}
	var profile struct {
		Data struct {
			BranchID string `json:"branchId"`
			CorpID   string `json:"corpId"`
			UserID   string `json:"userId"`
		} `json:"data"`
	}
	if json.Unmarshal(login.LoginResult, &profile) != nil || strings.TrimSpace(profile.Data.BranchID) == "" ||
		strings.TrimSpace(profile.Data.CorpID) == "" || strings.TrimSpace(profile.Data.UserID) == "" {
		return errors.New("登录信息缺少院区、医院或用户 ID")
	}
	result, err := c.DoJSON(ctx, login, http.MethodPost, "/unitPackageService/baseData/branchGoods/importAll", map[string]any{
		"queryObject": map[string]string{"branchId": profile.Data.BranchID, "hosId": profile.Data.CorpID, "userId": profile.Data.UserID},
	})
	if err != nil {
		return err
	}
	if code := string(result["code"]); code != "0" && code != `"0"` {
		return errors.New("原站未返回导入成功状态")
	}
	return nil
}
