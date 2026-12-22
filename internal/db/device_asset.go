// device_assets 表存取：登录过的设备资产历史（按稳定机器码去重）。
//
// 机器码由客户端基于主板 ID/SN + CPU 标识混合哈希生成，主板与 CPU 一般不更换，
// 因此同一台机器重装系统/换网卡后仍能归并到同一条记录。机器码为空时不建档。
package db

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	"mochi-oa-server-go/internal/logger"
	"mochi-oa-server-go/internal/types"
)

// assetHistoryLimit 限制登录历史保留条数，避免单条记录无限膨胀。
const assetHistoryLimit = 50

type loginEntry struct {
	UserID        *int64 `json:"userId,omitempty"`
	Username      string `json:"username"`
	LastLoginDate string `json:"lastLoginDate"`
	IP            string `json:"ip,omitempty"`
}

func marshalJSON(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	s := string(b)
	if s == "null" || s == "[]" {
		return ""
	}
	return s
}

// appendLoginHistory 追加本次登录记录；超限时截断保留最近若干条。
func appendLoginHistory(oldJSON string, userID *int64, username, ip string, now time.Time) string {
	var list []loginEntry
	if oldJSON != "" {
		_ = json.Unmarshal([]byte(oldJSON), &list)
	}
	list = append(list, loginEntry{
		UserID:        userID,
		Username:      username,
		LastLoginDate: now.Format(time.RFC3339),
		IP:            strings.TrimSpace(ip),
	})
	if len(list) > assetHistoryLimit {
		list = list[len(list)-assetHistoryLimit:]
	}
	return marshalJSON(list)
}

// UpsertDeviceAsset 按 machine_code 幂等建档：不存在则插入，存在则刷新硬件摘要；
// RecordHistory=true 时累积登录历史。
func (s *MySqlStore) UpsertDeviceAsset(ctx context.Context, in UpsertDeviceAssetInput) error {
	code := strings.TrimSpace(in.MachineCode)
	if code == "" {
		return nil
	}
	var row types.DeviceAssetRow
	err := s.gorm.WithContext(ctx).Where("machine_code = ?", code).First(&row).Error
	if err == nil {
		// 身份/系统段（hostname/os/board）两条链路都会带，可直接覆盖；
		// 硬件摘要段仅在本次输入非空时刷新——登录链路只登记身份与历史，不采集硬件，
		// 空值若无条件覆盖会把被控端上报链路落库的内存/CPU/GPU/MAC/磁盘/网卡摘要冲掉。
		updates := map[string]any{
			"hostname": in.Hostname,
			"os":       in.OS,
			"board":    in.Board,
		}
		if in.MEM != "" {
			updates["mem"] = in.MEM
		}
		if len(in.CPUs) > 0 {
			updates["cpus"] = marshalJSON(in.CPUs)
		}
		if len(in.GPUs) > 0 {
			updates["gpus"] = marshalJSON(in.GPUs)
		}
		if len(in.MACs) > 0 {
			updates["macs"] = marshalJSON(in.MACs)
		}
		if len(in.DiskList) > 0 {
			updates["disk_list"] = marshalJSON(in.DiskList)
		}
		if len(in.NetDevices) > 0 {
			updates["net_devices"] = marshalJSON(in.NetDevices)
		}
		if in.RecordHistory {
			updates["login_history"] = appendLoginHistory(row.LoginHistory, in.UserID, in.Username, in.LoginIP, time.Now())
		}
		if err := s.gorm.WithContext(ctx).Model(&types.DeviceAssetRow{}).
			Where("machine_code = ?", code).Updates(updates).Error; err != nil {
			logger.Error("db/asset", "设备历史刷新失败", "machineCode", code, "error", err.Error())
			return err
		}
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		logger.Error("db/asset", "查询设备历史失败", "machineCode", code, "error", err.Error())
		return err
	}
	loginHistory := ""
	if in.RecordHistory {
		loginHistory = appendLoginHistory("", in.UserID, in.Username, in.LoginIP, time.Now())
	}
	if err := s.gorm.WithContext(ctx).Create(&types.DeviceAssetRow{
		MachineCode:  code,
		Hostname:     in.Hostname,
		OS:           in.OS,
		Board:        in.Board,
		MEM:          in.MEM,
		LoginHistory: loginHistory,
		CPUs:         marshalJSON(in.CPUs),
		GPUs:         marshalJSON(in.GPUs),
		MACs:         marshalJSON(in.MACs),
		DiskList:     marshalJSON(in.DiskList),
		NetDevices:   marshalJSON(in.NetDevices),
	}).Error; err != nil {
		logger.Error("db/asset", "设备历史建档失败", "machineCode", code, "error", err.Error())
		return err
	}
	return nil
}

// latestLoginTime 取登录历史最后一条的登录时间；无历史或解析失败返回零值。
func latestLoginTime(row types.DeviceAssetRow) time.Time {
	var list []loginEntry
	if strings.TrimSpace(row.LoginHistory) == "" {
		return time.Time{}
	}
	if err := json.Unmarshal([]byte(row.LoginHistory), &list); err != nil || len(list) == 0 {
		return time.Time{}
	}
	last := list[len(list)-1]
	if t, err := time.Parse(time.RFC3339, last.LastLoginDate); err == nil {
		return t
	}
	return time.Time{}
}

// ListDeviceAssets 返回全部设备资产历史，按各设备最近一次登录时间降序；
// 无登录历史的记录排在末尾。
func (s *MySqlStore) ListDeviceAssets(ctx context.Context) ([]types.DeviceAssetRow, error) {
	var rows []types.DeviceAssetRow
	err := s.gorm.WithContext(ctx).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	sort.SliceStable(rows, func(i, j int) bool {
		ti, tj := latestLoginTime(rows[i]), latestLoginTime(rows[j])
		if ti.IsZero() || tj.IsZero() {
			return !ti.IsZero() && tj.IsZero()
		}
		return ti.After(tj)
	})
	return rows, nil
}
