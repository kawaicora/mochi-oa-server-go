// Package config 是服务端配置加载器，逐项移植自源仓库 server/src/config.ts。
//
// 加载顺序：先读工作目录下的 .env（godotenv，文件不存在则跳过不报错），
// 再用真实环境变量覆盖（os.Getenv 优先，与 dotenv 注入 process.env 后再读的语义一致）。
//
// 全部字段语义、默认值、解析规则与 config.ts 1:1 对齐，包括：
//   - bool 解析：'1'/'true'（不区分大小写）为 true，缺省取默认值；
//   - TRANSPORTS 逗号解析、ICE_SERVERS JSON 或逗号解析；
//   - CORS_ORIGIN '*' 或逗号列表；
//   - SSL_KEY+SSL_CERT 同时存在才启用 HTTPS；
//   - SERVER_ADMIN_USERS 为空回退 ADMIN_USER；
//   - MAIL_HOST 存在即启用环境级主邮件；
//   - AFDIAN_USER_ID 存在即启用爱发电；
//   - FILE_BASE_URL 缺省时拼 http://{HOST}:{PORT} 并去掉尾部斜杠。
package config

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/joho/godotenv"

	"mochi-oa-server-go/internal/logger"
)

// Transport 是 socket.io 传输方式。
type Transport = string

// IceServer 是 WebRTC ICE 服务器（stun/turn），下发给客户端建 P2P 用。
type IceServer struct {
	URLs       any    `json:"urls"`                 // string 或 []string
	Username   string `json:"username,omitempty"`   // turn 鉴权用户名
	Credential string `json:"credential,omitempty"` // turn 鉴权凭证
}
type iceWrapper struct {
	IceServers []IceServer `json:"iceServers"`
}

// HTTPSConfig 是直接提供 HTTPS 时的证书；nil 表示 HTTP。
type HTTPSConfig struct {
	Key  string
	Cert string
}

// MySQLConfig 是 MySQL 连接配置。
type MySQLConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	Database string
	// AutoCreateDatabase 为 true 时启动阶段自动建库（CREATE DATABASE IF NOT EXISTS），
	// 对应环境变量 AUTO_CREATE_DATABASE，默认开启。
	AutoCreateDatabase bool
	// AutoMigrate 为 true 时启动阶段用 GORM AutoMigrate 建缺失的表/列/索引，
	// 对应环境变量 AUTO_MIGRATE，默认开启。
	AutoMigrate bool
}

// CloudflareTURNConfig 是 Cloudflare TURN 动态取 ICE 配置；nil 表示未启用。
type CloudflareTURNConfig struct {
	Enabled bool
	KeyID   string
	Token   string
	TTL     int // 凭证有效期（秒），默认 86400
}

// FileConfig 是本地文件存储配置。
type FileConfig struct {
	Dir            string
	PublicBase     string // 公开访问源（origin，不带 /files）
	MaxBytes       int64  // 单文件大小上限（字节）
	UseRelativeURL bool   // true=返回 /files/xxx 相对路径
}

// AdminConfig 是初始管理员（首次启动播种）；Username/Password 空串表示未配置。
type AdminConfig struct {
	Username string
	Password string
}

// ServerMailConfig 是服务器级主邮件配置（来自 .env/Docker）。
type ServerMailConfig struct {
	Host      string
	Port      int
	Secure    bool // true=SSL/TLS 直连(465)；false=明文/STARTTLS
	User      string
	Password  string
	FromEmail string // 发信地址，缺省用 User
	FromName  string // 发件显示名
	Enabled   bool
}

// AfdianConfig 是爱发电开放平台配置；UserID 存在即启用。
type AfdianConfig struct {
	UserID    string
	Token     string // 敏感值，绝不进日志
	PublicKey string // webhook 验签公钥 PEM
}

// ServerConfig 是全局配置根结构（对应 config.ts 的 ServerConfig）。
type ServerConfig struct {
	Host               string
	Port               int
	HTTPS              *HTTPSConfig // nil=HTTP
	CORSStar           bool         // true=CORSOrigin 为 '*'；false 时用 CORSList
	CORSList           []string     // 逗号分隔的来源列表（CORSStar=false 时有效）
	Transports         []Transport
	TrustProxy         bool
	Path               string
	LogSocketIODetails bool
	Storage            string // "mysql" | "memory"
	MySQL              MySQLConfig
	JWTSecret          string
	JWTExpiresIn       string
	IceServers         []IceServer
	IceCloudflare      *CloudflareTURNConfig // nil=未启用
	File               FileConfig
	Admin              AdminConfig
	ServerAdmins       []string
	Mail               *ServerMailConfig // nil=未配置环境级主邮件
	Afdian             *AfdianConfig     // nil=未启用
	// LiveKit SFU 配置（视频会议/远程查看统一走 SFU）。nil=未配置（相关功能明确报不可用，不影响其他功能）。
	LiveKit *LiveKitConfig
	// ReportRemindDaily 日报未交提醒时刻（"HH:MM"，当地时间），默认 18:00。
	ReportRemindDaily string
	// ReportRemindWeekly 周报未交提醒时刻（"HH:MM"，当地时间；仅周五触发），默认 18:00。
	ReportRemindWeekly string
	// Proxy 出网代理配置（默认全部不启用，不影响现有服务）。
	Proxy ProxyConfig
}

// ProxyServerEntry 是 .env PROXY_SERVERS JSON 数组里配置的一个附加出网代理服务器。
// 服务端自身出网代理（HTTP/SOCKS5 监听）总是作为代理列表第一项，其余来自 PROXY_SERVERS。
// 每个条目 = 代理服务器连接地址 + 第三方开户/删号 API 地址；账号由服务端调第三方 API 开通后落库，再下发客户端。
type ProxyServerEntry struct {
	Name      string `json:"name"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	Type      string `json:"type"` // http | socks5
	User      string `json:"user"`
	Password  string `json:"password"`
	APIBase   string `json:"apiBase"`     // 第三方代理 API 根地址
	APIKey    string `json:"apiKey"`      // 调用第三方 API 的鉴权密钥
	CreateAPI string `json:"createAccountApi"` // 开户接口（完整 URL 或相对 APIBase）
	DeleteAPI string `json:"deleteAccountApi"` // 删号接口（完整 URL 或相对 APIBase）
}

// Label 返回展示名：优先配置名，否则 "host:port"，供客户端代理列表下拉显示。
func (e ProxyServerEntry) Label() string {
	if e.Name != "" {
		return e.Name
	}
	return e.Host + ":" + strconv.Itoa(e.Port)
}

// ProxyConfig 是无外网员工出网代理（HTTP 隧道 + SOCKS5）配置。
// 默认全部关闭；PROXY_ENABLED=true 时 main.go 才起代理监听（失败降级打日志继续主服务）。
// 标准口径：HTTP 代理 8080 隧道内同时承载 HTTP 与 HTTPS 目标，不另开代理链路 TLS 端口。
type ProxyConfig struct {
	Enabled    bool               // PROXY_ENABLED，默认 false
	HTTPPort   int                // PROXY_HTTP_PORT，HTTP 代理端口（隧道内承载 HTTP/HTTPS）
	SOCKS5Port int                // PROXY_SOCKS5_PORT，SOCKS5 端口（TCP CONNECT + UDP ASSOCIATE）
	Servers    []ProxyServerEntry // PROXY_SERVERS，JSON 数组（服务端自身出网代理外的附加项）
}

// parseProxyServers 解析 PROXY_SERVERS（JSON 数组）。
// 空串返回 nil；非合法 JSON 数组记日志后忽略；条目缺 host/非法端口则跳过。
func parseProxyServers(s string) []ProxyServerEntry {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	var raw []ProxyServerEntry
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		logger.Warn("config", "PROXY_SERVERS 非合法 JSON 数组，已忽略", "error", err.Error())
		return nil
	}
	out := make([]ProxyServerEntry, 0, len(raw))
	for _, e := range raw {
		e.Host = strings.TrimSpace(e.Host)
		e.User = strings.TrimSpace(e.User)
		e.Password = strings.TrimSpace(e.Password)
		e.Type = strings.TrimSpace(e.Type)
		if e.Type == "" {
			e.Type = "http"
		}
		e.APIBase = strings.TrimSpace(e.APIBase)
		e.APIKey = strings.TrimSpace(e.APIKey)
		e.CreateAPI = strings.TrimSpace(e.CreateAPI)
		e.DeleteAPI = strings.TrimSpace(e.DeleteAPI)
		if e.Host == "" || e.Port <= 0 || e.Port > 65535 {
			continue
		}
		out = append(out, e)
	}
	return out
}

// LiveKitConfig 是 SFU 媒体服务器配置（视频会议 / 远程设备查看统一走 LiveKit）。
// 来自 .env 的 LIVEKIT_* 系列；APIKey/APISecret 为服务端签发 access token 用，绝不下发给客户端。
type LiveKitConfig struct {
	URL        string // wss://live.kawaimoe.org
	APIKey     string
	APISecret  string
	RoomPrefix string // 业务房间前缀，默认 "oa"
}

var (
	once sync.Once
	cfg  *ServerConfig
)

// Load 返回全局配置单例（sync.Once，只加载一次）。
// 先读 .env（不存在不报错），再叠加真实环境变量。
func Load() *ServerConfig {
	once.Do(func() {
		// godotenv 默认不覆盖已有环境变量；文件不存在时吞掉错误（与 dotenv 静默语义一致）。
		_ = godotenv.Load()
		cfg = build()
		logger.Info("config", "配置加载完成",
			"host", cfg.Host, "port", cfg.Port, "storage", cfg.Storage,
			"cors_star", cfg.CORSStar, "https", cfg.HTTPS != nil,
			"mail", cfg.Mail != nil, "afdian", cfg.Afdian != nil)
	})
	return cfg
}

// Get 是 Load 的别名，便于已加载场景直接取单例。
func Get() *ServerConfig { return Load() }

// boolEnv 解析布尔环境变量：未设置取默认值；否则 '1' 或 'true'（不区分大小写）为 true。
func boolEnv(key string, dft bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return dft
	}
	if v == "1" {
		return true
	}
	return strings.ToLower(v) == "true"
}

// intEnv 解析整数环境变量：未设置/解析失败取默认值（对齐 Number(undefined)||默认）。
func intEnv(key string, dft int) int {
	v, ok := os.LookupEnv(key)
	if !ok || v == "" {
		return dft
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return dft
	}
	return n
}

// strEnv 读取字符串环境变量，未设置取默认值。
func strEnv(key, dft string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return dft
}

// transports 解析 TRANSPORTS：默认 websocket,polling；过滤非法值；空则回退默认。
func transports() []Transport {
	raw := strEnv("TRANSPORTS", "websocket,polling")
	parts := strings.Split(raw, ",")
	out := make([]Transport, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "websocket" || t == "polling" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return []Transport{"websocket", "polling"}
	}
	return out
}

// iceServers 解析 ICE_SERVERS：JSON 数组 或 逗号分隔 stun/turn URL；默认公共 STUN。
func iceServers() []IceServer {
	const mod = "config"
	raw := strings.TrimSpace(os.Getenv("ICE_SERVERS"))
	dft := []IceServer{{URLs: []string{"stun:stun.l.google.com:19302"}}}

	if raw == "" {
		logger.Info(mod, "ICE_SERVERS env empty, use default stun")
		return dft
	}

	// 场景1：外层大包装 { "iceServers": [...] }
	if strings.HasPrefix(raw, "{") {
		var wrapper iceWrapper
		err := json.Unmarshal([]byte(raw), &wrapper)
		if err == nil && len(wrapper.IceServers) > 0 {
			logger.Info(mod, "loaded ICE servers from wrapped object", "count", len(wrapper.IceServers))
			return wrapper.IceServers
		}
		logger.Warn(mod, "parse wrapped iceServers failed", "error", err)
	}

	// 场景2：直接数组 [...]
	if strings.HasPrefix(raw, "[") {
		var arr []IceServer
		err := json.Unmarshal([]byte(raw), &arr)
		if err == nil && len(arr) > 0 {
			logger.Info(mod, "loaded ICE servers from json array", "count", len(arr))
			return arr
		}
		logger.Warn(mod, "ICE_SERVERS json array parse error", "error", err)
		return dft
	}

	// 场景3：逗号分隔简易url列表（向后兼容）
	parts := strings.Split(raw, ",")
	out := make([]IceServer, 0, len(parts))
	for _, u := range parts {
		u = strings.TrimSpace(u)
		if u != "" {
			out = append(out, IceServer{URLs: []string{u}})
		}
	}
	if len(out) == 0 {
		logger.Warn(mod, "ICE_SERVERS comma split empty, fallback default stun")
		return dft
	}
	logger.Info(mod, "loaded ICE servers from comma list", "count", len(out))
	return out
}

// serverAdmins 取服务器管理员用户名列表：SERVER_ADMIN_USERS 优先，为空回退 ADMIN_USER。
func serverAdmins() []string {
	raw := strings.TrimSpace(os.Getenv("SERVER_ADMIN_USERS"))
	var list []string
	if raw != "" {
		for _, u := range strings.Split(raw, ",") {
			if u = strings.TrimSpace(u); u != "" {
				list = append(list, u)
			}
		}
	} else if admin := strings.TrimSpace(os.Getenv("ADMIN_USER")); admin != "" {
		list = []string{admin}
	}
	// 去重（对齐 new Set(list)）
	seen := map[string]struct{}{}
	out := make([]string, 0, len(list))
	for _, u := range list {
		if _, dup := seen[u]; !dup {
			seen[u] = struct{}{}
			out = append(out, u)
		}
	}
	return out
}

// serverMail 构造环境级主邮件：MAIL_HOST 存在即启用。
func serverMail() *ServerMailConfig {
	host := strings.TrimSpace(os.Getenv("MAIL_HOST"))
	if host == "" {
		return nil
	}
	user := strings.TrimSpace(os.Getenv("MAIL_USER"))
	return &ServerMailConfig{
		Host:      host,
		Port:      intEnv("MAIL_PORT", 465),
		Secure:    boolEnv("MAIL_SECURE", true),
		User:      user,
		Password:  os.Getenv("MAIL_PASSWORD"),
		FromEmail: orDefault(strings.TrimSpace(os.Getenv("MAIL_FROM")), user),
		FromName:  strings.TrimSpace(os.Getenv("MAIL_FROM_NAME")),
		Enabled:   boolEnv("MAIL_ENABLED", true),
	}
}

// afdianConfig 构造爱发电配置：AFDIAN_USER_ID 存在即启用。
func afdianConfig() *AfdianConfig {
	uid := strings.TrimSpace(os.Getenv("AFDIAN_USER_ID"))
	if uid == "" {
		return nil
	}
	return &AfdianConfig{
		UserID:    uid,
		Token:     os.Getenv("AFDIAN_TOKEN"),
		PublicKey: strings.TrimSpace(os.Getenv("AFDIAN_WEBHOOK_PUBLIC_KEY")),
	}
}

// orDefault 空串回退到备用值。
func orDefault(v, dft string) string {
	if v == "" {
		return dft
	}
	return v
}

// liveKitConfig 构造 LiveKit SFU 配置：URL 与 API_SECRET 同时存在才启用（缺密钥无法签发 token）。
func liveKitConfig() *LiveKitConfig {
	url := strings.TrimSpace(os.Getenv("LIVEKIT_URL"))
	secret := os.Getenv("LIVEKIT_API_SECRET")
	if url == "" || secret == "" {
		return nil
	}
	return &LiveKitConfig{
		URL:        url,
		APIKey:     os.Getenv("LIVEKIT_API_KEY"),
		APISecret:  secret,
		RoomPrefix: orDefault(strings.TrimSpace(os.Getenv("LIVEKIT_ROOM_PREFIX")), "oa"),
	}
}

// build 组装完整配置（对应 loadConfig）。
func build() *ServerConfig {
	host := strEnv("HOST", "0.0.0.0")
	port := intEnv("PORT", 80)

	// CORS：未设置 或 '*' → 通配；否则逗号列表。
	corsRaw, corsSet := os.LookupEnv("CORS_ORIGIN")
	corsStar := true
	var corsList []string
	if corsSet && corsRaw != "*" && corsRaw != "" {
		corsStar = false
		for _, s := range strings.Split(corsRaw, ",") {
			if s = strings.TrimSpace(s); s != "" {
				corsList = append(corsList, s)
			}
		}
	}

	// HTTPS：SSL_KEY 与 SSL_CERT 同时存在才启用。
	var httpsCfg *HTTPSConfig
	if k, c := os.Getenv("SSL_KEY"), os.Getenv("SSL_CERT"); k != "" && c != "" {
		httpsCfg = &HTTPSConfig{Key: k, Cert: c}
	}

	// Cloudflare TURN：ICE_USE_CLOUDFLARE 开启 且 token 存在才启用。
	var iceCF *CloudflareTURNConfig
	if boolEnv("ICE_USE_CLOUDFLARE", false) && os.Getenv("CLOUDFLARE_TURN_TOKEN") != "" {
		iceCF = &CloudflareTURNConfig{
			Enabled: true,
			KeyID:   strings.TrimSpace(os.Getenv("CLOUDFLARE_TURN_KEY_ID")),
			Token:   os.Getenv("CLOUDFLARE_TURN_TOKEN"),
			TTL:     intEnv("ICE_SERVERS_TOKEN_SECOND", 86400),
		}
	}

	// FILE_BASE_URL 缺省拼 http://{HOST}:{PORT}，并去掉尾部斜杠。
	publicBase := strEnv("FILE_BASE_URL", "")
	if publicBase == "" {
		publicBase = "http://" + host + ":" + strconv.Itoa(port)
	}
	publicBase = strings.TrimRight(publicBase, "/")

	// 只有 MySQL 一种存储实现（memory 模式已移除）
	storage := "mysql"

	return &ServerConfig{
		Host:               host,
		Port:               port,
		HTTPS:              httpsCfg,
		CORSStar:           corsStar,
		CORSList:           corsList,
		Transports:         transports(),
		TrustProxy:         boolEnv("TRUST_PROXY", false),
		Path:               strEnv("SOCKET_PATH", "/socket.io"),
		LogSocketIODetails: boolEnv("LOG_SOCKETIO_DETAILS", false),
		Storage:            storage,
		MySQL: MySQLConfig{
			Host:               strEnv("MYSQL_HOST", "127.0.0.1"),
			Port:               intEnv("MYSQL_PORT", 3306),
			User:               strEnv("MYSQL_USER", "root"),
			Password:           os.Getenv("MYSQL_PASSWORD"),
			Database:           strEnv("MYSQL_DATABASE", "mochioa"),
			AutoCreateDatabase: boolEnv("AUTO_CREATE_DATABASE", true),
			AutoMigrate:        boolEnv("AUTO_MIGRATE", true),
		},
		JWTSecret:     strEnv("JWT_SECRET", "change-me-in-production"),
		JWTExpiresIn:  strEnv("JWT_EXPIRES_IN", "30d"),
		IceServers:    iceServers(),
		IceCloudflare: iceCF,
		File: FileConfig{
			Dir:            strEnv("FILE_DIR", "./data"),
			PublicBase:     publicBase,
			MaxBytes:       int64(intEnv("FILE_MAX_BYTES", 20*1024*1024)),
			UseRelativeURL: boolEnv("USE_RELATIVE_FILE_URL", true),
		},
		Admin: AdminConfig{
			Username: os.Getenv("ADMIN_USER"),
			Password: os.Getenv("ADMIN_PASSWORD"),
		},
		ServerAdmins: serverAdmins(),
		Mail:         serverMail(),
		Afdian:       afdianConfig(),
		LiveKit:      liveKitConfig(),
		// 日报/周报未交提醒时刻（HH:MM，当地时间；周报仅周五触发）。
		ReportRemindDaily:  strEnv("REPORT_REMIND_DAILY", "18:00"),
		ReportRemindWeekly: strEnv("REPORT_REMIND_WEEKLY", "18:00"),
		// 出网代理：默认关闭，不影响现有服务。
		Proxy: ProxyConfig{
			Enabled:    boolEnv("PROXY_ENABLED", false),
			HTTPPort:   intEnv("PROXY_HTTP_PORT", 8080),
			SOCKS5Port: intEnv("PROXY_SOCKS5_PORT", 1080),
			Servers:    parseProxyServers(strEnv("PROXY_SERVERS", "")),
		},
	}
}
