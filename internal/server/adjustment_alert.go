package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"nimaime/spdhelper/internal/materials"
)

type adjustmentAlerts struct {
	Failed  map[string]bool `json:"failed"`
	Pending map[string]bool `json:"pending"`
}

func (s *Server) failedAdjustmentIDs(ctx context.Context) (map[string]bool, error) {
	service, ok := s.Materials.(*materials.Service)
	if !ok || service == nil || service.DB == nil {
		return nil, errors.New("未连接 SPD 数据库")
	}
	ctx, cancel := context.WithTimeout(ctx, service.QueryTimeout)
	defer cancel()
	// adjustMgr 的两套审核字典均以主单状态 60 表示生效失败。驳回、同步标志和明细日志不参与判定。
	rows, err := service.DB.QueryContext(ctx, "SELECT id FROM adjust_price_main WHERE status = 60")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}
	return ids, rows.Err()
}

func (s *Server) checkAdjustmentFailures(ctx context.Context, level notificationLevel) (string, error) {
	current, err := s.failedAdjustmentIDs(ctx)
	if err != nil {
		return "查询调价单失败", err
	}
	db, err := taskDB(s.Config.Server.DataDir)
	if err != nil {
		return "读取告警记录失败", err
	}
	defer db.Close()
	cfg := s.Config.Database
	source := fmt.Sprintf("%s:%d/%s", cfg.Host, cfg.Port, cfg.Name)
	var raw string
	var state adjustmentAlerts
	err = db.QueryRowContext(ctx, "SELECT state FROM adjustment_alerts WHERE source=?", source).Scan(&raw)
	first := errors.Is(err, sql.ErrNoRows)
	if first {
		// 首次成功查询（包括零条）只建立基线，避免升级时推送全部历史失败单。
		state.Pending = make(map[string]bool)
	} else {
		if err != nil {
			return "读取告警记录失败", err
		}
		if err := json.Unmarshal([]byte(raw), &state); err != nil || state.Failed == nil || state.Pending == nil {
			return "读取告警记录失败", errors.New("调价单告警记录无效")
		}
		// 同一单持续失败不重复发送，观察到退出失败状态后再次失败则重新告警。
		for id := range current {
			if !state.Failed[id] {
				state.Pending[id] = true
			}
		}
	}
	save := func() error {
		data, err := json.Marshal(state)
		if err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, `INSERT INTO adjustment_alerts(source,state) VALUES(?,?)
 ON CONFLICT(source) DO UPDATE SET state=excluded.state`, source, string(data))
		return err
	}
	// 先落盘再推送，Bark 不可用期间即使重启或单据状态改变也能补发。
	if first || !maps.Equal(current, state.Failed) {
		state.Failed = current
		if err := save(); err != nil {
			return "保存告警记录失败", err
		}
	}
	if s.Config.BarkURL == "" {
		return "未配置 Bark 地址，无法发送告警", errors.New("未配置 Bark 地址")
	}
	if first {
		return fmt.Sprintf("已记录 %d 张历史失败单", len(current)), nil
	}
	if len(state.Pending) == 0 {
		return "无新增失败单", nil
	}
	ids := slices.Sorted(maps.Keys(state.Pending))
	body := fmt.Sprintf("发现 %d 张调价单生效失败，请核查单号 %s", len(ids), strings.Join(ids, "、"))
	if err := s.sendNotification(ctx, "调价单生效失败", body, level); err != nil {
		return fmt.Sprintf("%s，%d 张待重试", err, len(ids)), err
	}
	clear(state.Pending)
	if err := save(); err != nil {
		return "告警已发送，保存记录失败", err
	}
	return fmt.Sprintf("已发送 %d 张失败单告警", len(ids)), nil
}
