// Package rtcdev dev.go —— 远程设备控制转发层（被控端=客户端 app，控制端=/view/admin 电脑控制面板）。
// 1:1 复刻自源仓库 server/src/handlers/dev.ts。
//
// 角色语义：
//   - 被控端（桌面客户端 app，登录后经 socket 上报）：dev:register/dev:heartbeat/dev:devices/dev:sys/dev:signal(dev:execResult/dev:termOut/dev:termClose 回传）；
//   - 控制端（浏览器，需 SERVER_ADMIN）：dev:view/dev:enumerate/dev:start/dev:stop/dev:execRemote/dev:termOpen/dev:termIn/dev:termClose。
//
// 在线远程设备表 devices 为包级进程内注册表（对标 TS 的 new Map）；Go 多协程并发，
// 统一由 devMu 互斥锁保护。lastSeen 在 register/heartbeat/sys 时刷新，断线即删；
// 另有防御性扫表：连接已不存在或超 90 秒无心跳/上报的条目一并清除（对标 TS 断线清理语义）。
package rtcdev

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"mochi-oa-server-go/internal/config"
	"mochi-oa-server-go/internal/db"
	"mochi-oa-server-go/internal/handlers/admin"
	"mochi-oa-server-go/internal/logger"
	"mochi-oa-server-go/internal/socketapi"
	"mochi-oa-server-go/internal/util"
)

// countAny 统计上报条目数：cams/mics 字段是 any（可能是数组，也可能是 null/其它），
// 只用于日志，取值失败按 0 计。
func countAny(v any) int {
	if v == nil {
		return 0
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return rv.Len()
	default:
		return 0
	}
}

// deviceStaleAfter 是心跳超时阈值：超此时长无 register/heartbeat/sys 上报即视为离线。
const deviceStaleAfter = 90 * time.Second

// remoteDevice 是在线远程设备（被控端）。
type remoteDevice struct {
	deviceID   string
	conn       socketapi.Conn
	name       string
	osName     string
	ip         string
	username   string
	userID     int64
	lastSeen   int64
	controller string // 当前控制它的浏览器 socketId（""=无）
	sys        *deviceSys
}

// deviceSys 是被控端上报的系统信息快照（dev:sys）。
type deviceSys struct {
	Info any   `json:"info"`
	Perf any   `json:"perf"`
	Ts   int64 `json:"ts"`
}

// devices 在线远程设备表：deviceId -> *remoteDevice。
var (
	devMu   sync.Mutex
	devices = map[string]*remoteDevice{}
)

// DeviceSnapshot 是远程设备注册表快照条目（供管理后台 admin:listDevices 与本机设备合并）。
type DeviceSnapshot struct {
	DeviceID string
	Name     string
	Username string
	OS       string
	IP       string
	Online   bool
	Info     any
	Perf     any
	Ts       int64
}

// ListDevices 返回远程设备注册表快照（只读拷贝；不改 register/heartbeat/断线任何现有逻辑）。
// online 判定与 TS remoteDevices 一致：lastSeen 在 30 秒窗口内视为在线。
func ListDevices() []DeviceSnapshot {
	devMu.Lock()
	defer devMu.Unlock()
	cutoff := time.Now().UnixMilli() - 30_000
	out := make([]DeviceSnapshot, 0, len(devices))
	for id, d := range devices {
		snap := DeviceSnapshot{
			DeviceID: id,
			Name:     d.name,
			Username: d.username,
			OS:       d.osName,
			IP:       d.ip,
			Online:   d.lastSeen >= cutoff,
		}
		if d.sys != nil {
			snap.Info = d.sys.Info
			snap.Perf = d.sys.Perf
			snap.Ts = d.sys.Ts
		}
		out = append(out, snap)
	}
	return out
}

// devInfoIn 是 upsert 入参（空串=该字段不更新）。
type devInfoIn struct {
	deviceID string
	name     string
	osName   string
	ip       string
	username string
}

// ==================== 请求体结构 ====================

type devRegisterReq struct {
	DeviceID *string `json:"deviceId"`
	Name     *string `json:"name"`
	OS       *string `json:"os"`
	IP       *string `json:"ip"`
	Username *string `json:"username"`
}

type devDevicesReq struct {
	DeviceID *string `json:"deviceId"`
	Cams     any     `json:"cams"`
	Mics     any     `json:"mics"`
}

type devSysReq struct {
	DeviceID *string `json:"deviceId"`
	Info     any     `json:"info"`
	Perf     any     `json:"perf"`
}

type devViewReq struct {
	DeviceID *string `json:"deviceId"`
}

type devStartReq struct {
	DeviceID *string `json:"deviceId"`
	Kind     *string `json:"kind"`
	Device   any     `json:"device"`
}

type devExecReq struct {
	DeviceID *string `json:"deviceId"`
	Shell    *string `json:"shell"`
	Cmd      *string `json:"cmd"`
}

type devExecResultReq struct {
	DeviceID *string  `json:"deviceId"`
	OK       *bool    `json:"ok"`
	ExitCode *float64 `json:"exitCode"`
	Stdout   *string  `json:"stdout"`
	Stderr   *string  `json:"stderr"`
}

type devTermOpenReq struct {
	DeviceID *string `json:"deviceId"`
	Shell    *string `json:"shell"`
}

type devTermInReq struct {
	DeviceID *string `json:"deviceId"`
	Data     *string `json:"data"`
}

type devTermOutReq struct {
	DeviceID *string `json:"deviceId"`
	Data     *string `json:"data"`
	IsErr    *bool   `json:"isErr"`
}

type devTermCloseReq struct {
	DeviceID *string  `json:"deviceId"`
	Code     *float64 `json:"code"`
}

// ==================== 内部函数 ====================

// send 给指定连接安全发送（对标 socket.connected 判断后 emit；Go 层 emit 本身即检查存活）。
func send(c socketapi.Conn, event string, payload any) {
	if c == nil {
		return
	}
	if err := c.Emit(event, payload); err != nil {
		logger.Error(module, "dev 转发发送失败", "event", event, "error", err.Error())
	}
}

// isSlave 判断该连接是否为被控端连接（对标 socket.data.isSlave 真值）。
func isSlave(c socketapi.Conn) bool {
	v, _ := c.Get(keyIsSlave).(bool)
	return v
}

// adminOf 判断连接是否 SERVER_ADMIN（转发到 admin.IsServerAdmin 唯一判定，含 store）。
func adminOf(c socketapi.Conn, cfg *config.ServerConfig, st db.Store) bool {
	a := authed(c)
	return a != nil && admin.IsServerAdmin(a, cfg, st)
}

// upsertDev 按 deviceId 幂等登记：已有则更新（含 socket，重连后新 socket 覆盖）；
// 没有则用传入信息 + socket 认证用户新建。返回 nil 表示缺 deviceId。
func upsertDev(c socketapi.Conn, info devInfoIn) *remoteDevice {
	if info.deviceID == "" {
		return nil
	}
	devMu.Lock()
	defer devMu.Unlock()
	if existing := devices[info.deviceID]; existing != nil {
		existing.lastSeen = nowMs()
		if existing.conn != c {
			// 重连/迁移：绑定到新 socket，避免后续事件被「设备不匹配/socket 不匹配」丢弃
			existing.conn = c
			c.Set(keyDeviceID, info.deviceID)
			c.Set(keyIsSlave, true)
		}
		if info.name != "" {
			existing.name = info.name
		}
		if info.osName != "" {
			existing.osName = info.osName
		}
		if info.ip != "" {
			existing.ip = info.ip
		}
		if info.username != "" {
			existing.username = info.username
		}
		return existing
	}
	u := authed(c)
	name := truncate(orDefault(info.name, "电脑"), 64)
	username := info.username
	if username == "" && u != nil {
		if u.Nick != "" {
			username = u.Nick
		} else {
			username = u.Username
		}
	}
	if username == "" {
		username = "电脑"
	}
	dev := &remoteDevice{
		deviceID: info.deviceID,
		conn:     c,
		name:     name,
		osName:   truncate(info.osName, 128),
		ip:       truncate(info.ip, 128),
		username: truncate(username, 64),
		lastSeen: nowMs(),
	}
	if u != nil {
		dev.userID = u.ID
	}
	c.Set(keyDeviceID, info.deviceID)
	c.Set(keyIsSlave, true)
	devices[info.deviceID] = dev
	logger.Info(module, "被控端上线", "deviceId", dev.deviceID, "name", dev.name,
		"os", dev.osName, "ip", dev.ip, "user", dev.username, "online", len(devices))
	return dev
}

// orDefault 空串回退。
func orDefault(v, dft string) string {
	if v == "" {
		return dft
	}
	return v
}

// strVal 安全读 *string。
func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// shellOf 取 shell 字段，空兜底 auto（对标 d.shell ?? 'auto'）。
func shellOf(p *string) string {
	if p == nil || strings.TrimSpace(*p) == "" {
		return "auto"
	}
	return *p
}

// collectMACs 汇总主出口网卡 MAC（去重、小写），返回数组；不参与机器码哈希。
func collectMACs(m map[string]any) []string {
	seen := map[string]bool{}
	var out []string
	push := func(v any) {
		mac := strings.ToLower(strOf(v))
		if mac == "" || seen[mac] || mac == "00:00:00:00:00:00" || strings.Count(mac, ":") != 5 {
			return
		}
		seen[mac] = true
		out = append(out, mac)
	}
	if mach, ok := m["machine"].(map[string]any); ok {
		switch v := mach["macs"].(type) {
		case []any:
			for _, x := range v {
				push(x)
			}
		case string:
			for _, x := range strings.Split(v, ",") {
				push(x)
			}
		}
	}
	if hw, ok := m["hardware"].(map[string]any); ok {
		if nets, ok := hw["networks"].([]any); ok {
			for _, n := range nets {
				if nm, ok := n.(map[string]any); ok {
					// 仅取连接外网的主出口网卡（default=true）MAC
					if dflt, _ := nm["default"].(bool); dflt {
						push(nm["mac"])
					}
				}
			}
		}
	}
	return out
}

// hwArray 取硬件快照中指定段的数组，缺失时返回 nil。
func hwArray(m map[string]any, key string) []any {
	if hw, ok := m["hardware"].(map[string]any); ok {
		if a, ok := hw[key].([]any); ok {
			return a
		}
	}
	return nil
}

// numStr 把上报的数值字段（JSON 数字反序列化为 float64，也兼容 int/int64/字符串）
// 转成去小数的整数字符串；取不到或为 0 时返回 ""。用于内存总量等字节量落库。
func numStr(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t <= 0 {
			return ""
		}
		return strconv.FormatInt(int64(t), 10)
	case int:
		if t <= 0 {
			return ""
		}
		return strconv.Itoa(t)
	case int64:
		if t <= 0 {
			return ""
		}
		return strconv.FormatInt(t, 10)
	case json.Number:
		return strings.TrimSpace(t.String())
	default:
		return ""
	}
}

// recordDeviceAsset 把上报设备按稳定机器码记入 device_assets 历史；无机器码或无 store 时静默跳过。
// 机器码由客户端基于主板 ID/SN + CPU 标识混合哈希生成；这里只做透传落库与摘要归并。
func recordDeviceAsset(st db.Store, info any, deviceID, username, ip, osName string) {
	if st == nil {
		return
	}
	m, _ := info.(map[string]any)
	if m == nil {
		return
	}
	mach, _ := m["machine"].(map[string]any)
	code := strings.TrimSpace(strOf(mach["code"]))
	if code == "" {
		return
	}
	board := strOf(mach["board"])
	if board == "" {
		board = strOf(m["board"])
	}
	_ = st.UpsertDeviceAsset(context.Background(), db.UpsertDeviceAssetInput{
		MachineCode: code,
		Hostname:    strOf(m["hostname"]),
		OS:          osName,
		Board:       board,
		MEM:         numStr(m["totalMem"]),
		CPUs:        hwArray(m, "cpu"),
		GPUs:        hwArray(m, "gpus"),
		MACs:        collectMACs(m),
		DiskList:    hwArray(m, "disks"),
		NetDevices:  hwArray(m, "networks"),
	})
}

// ==================== 注册入口 ====================

// RegisterDev 注册全部远程设备控制事件（对标 registerDevHandlers）。
func RegisterDev(c Ctx) {
	srv, st, cfg := c.Srv, c.Store, c.Config

	// 防御性扫表：断线清理的兜底——连接已消失或长时间无心跳的条目剔除。
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for range t.C {
			sweepDevices(srv)
		}
	}()

	// ---- 被控端注册/上线 ----
	srv.On("dev:register", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		var d devRegisterReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		u := authed(c)
		if deviceID == "" || u == nil {
			// logger.Info(module, "dev:register 拒绝", "deviceId", deviceID, "loggedIn", u != nil)
			ack(util.Fail("参数不合法"))
			return
		}
		devMu.Lock()
		_, existed := devices[deviceID]
		devMu.Unlock()
		dev := upsertDev(c, devInfoIn{
			deviceID: deviceID,
			name:     strVal(d.Name),
			osName:   strVal(d.OS),
			ip:       strVal(d.IP),
			username: strVal(d.Username),
		})
		if dev == nil {
			ack(util.Fail("参数不合法"))
			return
		}
		status := "added"
		if existed {
			status = "updated"
		}
		logger.Info(module, "被控端注册", "deviceId", deviceID, "status", status)
		ack(util.OK(map[string]any{"deviceId": deviceID, "status": status}))
	})

	// ---- 心跳保活（fire-and-forget：客户端不等 ack，服务端也不回） ----
	srv.On("dev:heartbeat", func(c socketapi.Conn, raw json.RawMessage, _ socketapi.Ack) {
		var d devRegisterReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		if deviceID == "" {
			return
		}
		dev := upsertDev(c, devInfoIn{
			deviceID: deviceID,
			name:     strVal(d.Name),
			osName:   strVal(d.OS),
			ip:       strVal(d.IP),
			username: strVal(d.Username),
		})
		if dev != nil {
			logger.Info(module, "心跳", "deviceId", deviceID, "name", dev.name)
		}
	})

	// ---- 被控端上报枚举设备 → 转发给控制端 ----
	srv.On("dev:devices", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		var d devDevicesReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		dev := upsertDev(c, devInfoIn{deviceID: deviceID})
		if dev == nil {
			logger.Info(module, "dev:devices 缺 deviceId")
			ack(util.Fail("缺少设备号"))
			return
		}
		cams, mics := d.Cams, d.Mics
		if cams == nil {
			cams = []any{}
		}
		if mics == nil {
			mics = []any{}
		}
		payload := map[string]any{"deviceId": deviceID, "cams": cams, "mics": mics}
		devMu.Lock()
		ctrlID := dev.controller
		devMu.Unlock()
		// 设备列表为空时打个日志：控制端菜单里显示「暂无设备」基本都卡在这一步，
		// 有这行就能立刻区分「被控端没上报」与「上报了但没转发给控制端」。
		logger.Info(module, "dev:devices 收到枚举结果", "deviceId", deviceID,
			"cams", countAny(cams), "mics", countAny(mics), "controller", ctrlID)
		if ctrlID != "" {
			send(connByID(srv, ctrlID), "dev:devices", payload)
		} else {
			logger.Warn(module, "dev:devices 无控制端可转发（控制端可能未先 dev:view）", "deviceId", deviceID)
		}
		ack(util.OK(map[string]any{"deviceId": deviceID}))
	})

	// ---- 被控端上报系统信息 → 存快照并转发给控制端 ----
	srv.On("dev:sys", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		var d devSysReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		// 动态包携带 info.user → 作为 username 兜底登记
		username := ""
		if m, _ := d.Info.(map[string]any); m != nil {
			username = strOf(m["user"])
		}
		dev := upsertDev(c, devInfoIn{deviceID: deviceID, username: username})
		if dev == nil {
			ack(util.Fail("缺少设备号"))
			return
		}
		now := nowMs()
		devMu.Lock()
		dev.lastSeen = now
		dev.sys = &deviceSys{Info: d.Info, Perf: d.Perf, Ts: now}
		// 完整基础信息（os/ip 齐全）→ updated，否则 lost（客户端将重发全量 register）
		complete := dev.osName != "" && dev.ip != ""
		ctrlID := dev.controller
		devMu.Unlock()
		// 按稳定机器码落设备资产历史（不存在则建档，存在则刷新最近在线与摘要）。
		recordDeviceAsset(st, d.Info, deviceID, username, dev.ip, dev.osName)
		if ctrlID != "" {
			ctrl := connByID(srv, ctrlID)
			if ctrl != nil {
				send(ctrl, "dev:sys", map[string]any{"deviceId": deviceID, "info": d.Info, "perf": d.Perf})
			} else {
				// 控制端已断开/刷新页面，清绑定，避免后续推送到死 socket
				devMu.Lock()
				if dev.controller == ctrlID {
					dev.controller = ""
				}
				devMu.Unlock()
			}
		}
		status := "lost"
		if complete {
			status = "updated"
		}
		ack(util.OK(map[string]any{"deviceId": deviceID, "status": status}))
	})

	// ---- 断开：清在线表 + 解除控制端绑定 + 广播离线 ----
	//
	// 这是设备离线的主判定路径：被控端进程被强杀时，操作系统会关闭它的 fd 并发出 FIN，
	// 服务端读循环立刻出错 → 立即触发这里。实测「强制退出」与「正常退出」都走这条路径。
	// （对端整机断电/拔网线没有 FIN，TCP 不马上报错，那种极端情况由 engine.io 的 ping
	//  超时兜底，以及 sweepDevices 的 deviceStaleAfter 清理条目。）
	srv.OnDisconnect(func(c socketapi.Conn, _ string) {
		type goneDev struct{ id, name, user string }
		offline := []goneDev{}
		devMu.Lock()
		for k, v := range devices {
			if v.conn == c {
				// 先记下名字再删（广播文案要用）
				offline = append(offline, goneDev{id: k, name: v.name, user: v.username})
				delete(devices, k)
			}
			if v.controller == c.ID() {
				v.controller = ""
			}
		}
		devMu.Unlock()
		if len(offline) > 0 {
			ids := make([]string, 0, len(offline))
			for _, o := range offline {
				ids = append(ids, o.id)
			}
			logger.Info(module, "被控端离线", "devices", strings.Join(ids, ","))
		}
		// 广播给所有端：其他被控端客户端 + 所有管理前端（管理前端据此停掉远程画面并回列表）
		for _, o := range offline {
			broadcastDevStatus(srv, o.id, false, o.name, o.user, "disconnected")
		}
	})

	// ---- 控制端请求查看某台远程电脑（绑定控制器；同一设备仅一个，抢占替换） ----
	srv.On("dev:view", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		if !adminOf(c, cfg, st) {
			ack(util.Fail("需要 SERVER_ADMIN 权限"))
			return
		}
		var d devViewReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		devMu.Lock()
		dev := devices[deviceID]
		if dev != nil {
			dev.controller = c.ID()
		}
		devMu.Unlock()
		if dev == nil {
			logger.Info(module, "dev:view 目标不存在", "deviceId", deviceID)
			ack(util.Fail("该设备已离线"))
			return
		}
		// SFU：控制端/被控端进同一 LiveKit room；被控端发布屏幕+声音，控制端订阅；键鼠走 LiveKit data。
		sfuURL, sfuToken, sfuRoomName := "", "", ""
		var slaveToken string
		if liveKitEnabled(cfg.LiveKit) {
			lk := cfg.LiveKit
			sfuRoomName = liveKitRoomName(lk, "remote:"+deviceID)
			ctrlTok, err1 := signLiveKitToken(lk, "ctrl-"+c.ID(), sfuRoomName)
			slaveTok, err2 := signLiveKitToken(lk, "slave-"+deviceID, sfuRoomName)
			if err1 != nil || err2 != nil {
				logger.Warn(module, "dev:view 签发 LiveKit token 失败", "deviceId", deviceID,
					"ctrlErr", err1, "slaveErr", err2)
			} else {
				sfuURL = lk.URL
				sfuToken = ctrlTok
				slaveToken = slaveTok
			}
		}
		// 通知被控端连接同一 SFU room 并准备发布屏幕（携带被控端 token）。
		viewMsg := map[string]any{"deviceId": deviceID}
		if sfuRoomName != "" {
			viewMsg["url"] = sfuURL
			viewMsg["token"] = slaveToken
			viewMsg["roomName"] = sfuRoomName
		}
		send(dev.conn, "dev:view", viewMsg)
		logger.Info(module, "控制端查看设备", "deviceId", deviceID, "name", dev.name)
		ack(util.OK(map[string]any{
			"deviceId":   deviceID,
			"name":       dev.name,
			"username":   dev.username,
			"os":         dev.osName,
			"ip":         dev.ip,
			"iceServers": cfg.IceServers, // 旧 P2P 信令用静态 ICE（新链路走 SFU，仅兼容旧客户端保留）
			"sys":        dev.sys,
			// SFU：控制端连接信息。
			"sfu": map[string]any{
				"url":      sfuURL,
				"token":    sfuToken,
				"roomName": sfuRoomName,
			},
		}))
	})

	// ---- 请求被控端枚举设备 ----
	srv.On("dev:enumerate", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		if !adminOf(c, cfg, st) {
			ack(util.Fail("需要 SERVER_ADMIN 权限"))
			return
		}
		var d devViewReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		devMu.Lock()
		dev := devices[deviceID]
		if dev != nil {
			dev.controller = c.ID()
		}
		devMu.Unlock()
		if dev == nil {
			ack(util.Fail("该设备已离线"))
			return
		}
		send(dev.conn, "dev:enumerate", map[string]any{"deviceId": deviceID})
		logger.Info(module, "dev:enumerate 已转发给被控端（等待其 dev:devices 回报）", "deviceId", deviceID)
		ack(util.OK(map[string]any{"deviceId": deviceID}))
	})

	// ---- 开始采集（camera/screen/mic） ----
	srv.On("dev:start", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		if !adminOf(c, cfg, st) {
			ack(util.Fail("需要 SERVER_ADMIN 权限"))
			return
		}
		var d devStartReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		devMu.Lock()
		dev := devices[deviceID]
		if dev != nil {
			dev.controller = c.ID()
		}
		devMu.Unlock()
		if dev == nil {
			ack(util.Fail("该设备已离线"))
			return
		}
		kind := strVal(d.Kind)
		if kind != "camera" && kind != "screen" && kind != "mic" {
			ack(util.Fail("采集类型不合法"))
			return
		}
		// SFU：dev:view 已向双方下发同一 room 的 token；被控端收到 dev:start 后在该 room publish 对应轨道（camera/screen/mic）。
		send(dev.conn, "dev:start", map[string]any{
			"deviceId":   deviceID,
			"kind":       kind,
			"device":     d.Device,
			"iceServers": cfg.IceServers,
		})
		ack(util.OK(map[string]any{"deviceId": deviceID, "kind": kind, "iceServers": cfg.IceServers}))
	})

	// ---- 停止采集 ----
	srv.On("dev:stop", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		if !adminOf(c, cfg, st) {
			ack(util.Fail("需要 SERVER_ADMIN 权限"))
			return
		}
		var d devViewReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		devMu.Lock()
		dev := devices[deviceID]
		devMu.Unlock()
		if dev == nil {
			ack(util.Fail("该设备已离线"))
			return
		}
		send(dev.conn, "dev:stop", map[string]any{"deviceId": deviceID})
		ack(util.OK(map[string]any{"deviceId": deviceID}))
	})

	// ---- 控制端远程执行命令 → 转发被控端 ----
	srv.On("dev:execRemote", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		if !adminOf(c, cfg, st) {
			ack(util.Fail("需要 SERVER_ADMIN 权限"))
			return
		}
		var d devExecReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		cmd := strings.TrimSpace(strVal(d.Cmd))
		devMu.Lock()
		dev := devices[deviceID]
		devMu.Unlock()
		if dev == nil {
			ack(util.Fail("该设备已离线"))
			return
		}
		if cmd == "" {
			ack(util.Fail("命令为空"))
			return
		}
		send(dev.conn, "dev:exec", map[string]any{
			"deviceId": deviceID,
			"shell":    shellOf(d.Shell),
			"cmd":      cmd,
		})
		ack(util.OK(map[string]any{"deviceId": deviceID}))
	})

	// ---- 被控端执行结果 → 转发给当前控制端 ----
	srv.On("dev:execResult", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		var d devExecResultReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		devMu.Lock()
		dev := devices[deviceID]
		match := dev != nil && dev.conn == c
		ctrlID := ""
		if match {
			ctrlID = dev.controller
		}
		devMu.Unlock()
		if !match {
			ack(util.Fail("设备不存在"))
			return
		}
		ok := false
		if d.OK != nil {
			ok = *d.OK
		}
		exitCode := 0.0
		if d.ExitCode != nil {
			exitCode = *d.ExitCode
		}
		payload := map[string]any{
			"deviceId": deviceID,
			"ok":       ok,
			"exitCode": int64(exitCode),
			"stdout":   strVal(d.Stdout),
			"stderr":   strVal(d.Stderr),
		}
		if ctrlID != "" {
			send(connByID(srv, ctrlID), "dev:execResult", payload)
		}
		ack(util.OK(map[string]any{"deviceId": deviceID}))
	})

	// ---- 交互终端：打开 ----
	srv.On("dev:termOpen", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		if !adminOf(c, cfg, st) {
			ack(util.Fail("需要 SERVER_ADMIN 权限"))
			return
		}
		var d devTermOpenReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		devMu.Lock()
		dev := devices[deviceID]
		if dev != nil {
			dev.controller = c.ID()
		}
		devMu.Unlock()
		if dev == nil {
			ack(util.Fail("该设备已离线"))
			return
		}
		send(dev.conn, "dev:termOpen", map[string]any{"deviceId": deviceID, "shell": shellOf(d.Shell)})
		ack(util.OK(map[string]any{"deviceId": deviceID}))
	})

	// ---- 交互终端：输入 ----
	srv.On("dev:termIn", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		if !adminOf(c, cfg, st) {
			ack(util.Fail("需要 SERVER_ADMIN 权限"))
			return
		}
		var d devTermInReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		devMu.Lock()
		dev := devices[deviceID]
		ctrlID := ""
		if dev != nil {
			ctrlID = dev.controller
		}
		devMu.Unlock()
		if dev == nil {
			ack(util.Fail("该设备已离线"))
			return
		}
		if ctrlID != c.ID() {
			ack(util.Fail("你不是该设备的控制器"))
			return
		}
		send(dev.conn, "dev:termIn", map[string]any{"deviceId": deviceID, "data": strVal(d.Data)})
		ack(util.OK(map[string]any{"deviceId": deviceID}))
	})

	// ---- 交互终端：输出（被控端→控制端） ----
	srv.On("dev:termOut", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		var d devTermOutReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		devMu.Lock()
		dev := devices[deviceID]
		match := dev != nil && dev.conn == c
		ctrlID := ""
		if match {
			ctrlID = dev.controller
		}
		devMu.Unlock()
		if !match {
			ack(util.Fail("设备不存在"))
			return
		}
		isErr := false
		if d.IsErr != nil {
			isErr = *d.IsErr
		}
		if ctrlID != "" {
			send(connByID(srv, ctrlID), "dev:termOut",
				map[string]any{"deviceId": deviceID, "data": strVal(d.Data), "isErr": isErr})
		}
		ack(util.OK(map[string]any{"deviceId": deviceID}))
	})

	// ---- 交互终端：关闭（双向） ----
	srv.On("dev:termClose", func(c socketapi.Conn, raw json.RawMessage, ack socketapi.Ack) {
		var d devTermCloseReq
		_ = json.Unmarshal(raw, &d)
		deviceID := strings.TrimSpace(strVal(d.DeviceID))
		devMu.Lock()
		dev := devices[deviceID]
		ctrlID := ""
		if dev != nil && dev.conn == c {
			ctrlID = dev.controller
		}
		devMu.Unlock()
		if dev == nil {
			ack(util.Fail("设备不存在"))
			return
		}
		if ctrlID != "" {
			// 被控端会话已结束 → 通知控制端
			code := 0.0
			if d.Code != nil {
				code = *d.Code
			}
			send(connByID(srv, ctrlID), "dev:termClose", map[string]any{"deviceId": deviceID, "code": int64(code)})
		} else {
			// 控制端主动关闭终端 → 转发被控端结束会话
			if !adminOf(c, cfg, st) {
				ack(util.Fail("需要 SERVER_ADMIN 权限"))
				return
			}
			send(dev.conn, "dev:termClose", map[string]any{"deviceId": deviceID})
		}
		ack(util.OK(map[string]any{"deviceId": deviceID}))
	})
}

// sweepDevices 防御性扫表：剔除连接已消失或超 deviceStaleAfter 无心跳的设备。
func sweepDevices(srv socketapi.Server) {
	cutoff := nowMs() - int64(deviceStaleAfter/time.Millisecond)
	type goneDev struct{ id, name, user string }
	offline := []goneDev{}
	devMu.Lock()
	removed := []string{}
	for k, v := range devices {
		gone := connByID(srv, v.conn.ID()) == nil
		if gone || v.lastSeen < cutoff {
			offline = append(offline, goneDev{id: k, name: v.name, user: v.username})
			delete(devices, k)
			removed = append(removed, k)
		}
	}
	devMu.Unlock()
	if len(removed) > 0 {
		logger.Info(module, "设备超时清理", "devices", strings.Join(removed, ","), "online", len(devices))
	}
	// 兜底通知：被清掉的设备也广播一次离线，避免前端还当它在线
	for _, o := range offline {
		broadcastDevStatus(srv, o.id, false, o.name, o.user, "removed")
	}
}

// broadcastDevStatus 把设备在线状态变化广播给所有连接（其他被控端客户端 + 所有管理前端）。
// 管理前端据此停掉远程画面、刷新设备卡片状态。
//
// 判定来源只有一处：管理/被控 socket 断开（OnDisconnect）。被控端进程被强杀时，
// 操作系统会关闭它的 fd 并发出 FIN，服务端读循环立刻出错，所以「强制退出」「正常退出」
// 都能立即走到。心跳阈值（deviceStaleAfter=90s）只用于兜底清理条目，不承担实时判定。
func broadcastDevStatus(srv socketapi.Server, deviceID string, online bool, name, username, reason string) {
	_ = srv.Broadcast("dev:status", map[string]any{
		"deviceId": deviceID,
		"online":   online,
		"name":     name,
		"username": username,
		"reason":   reason, // disconnected | removed
		"ts":       nowMs(),
	})
}
