// Package types 定义跨模块共享的数据结构。
//
// 包含三类：
//  1. Row struct（*Row 后缀）：对应 32 张数据库表，列名严格 snake_case（sequelize underscored）。
//     同时带 db 标签（历史扫描用途）与 gorm 标签（列类型/主键/索引/默认值，供 GORM 读写
//     与 AutoMigrate 建表）；DATE(3) 列用 time.Time，可空列用指针。
//  2. 负载 struct（无后缀）：对应 types.ts 的接口，序列化给客户端用，时间统一为 ISO 字符串。
//  3. Auth：socket 认证中间件写入连接的身份结构（对标 index.ts 的 socket.data.auth）。
//
// DataTypes 映射：INTEGER→int、BIGINT→int64、TINYINT(1)/BOOLEAN→bool、STRING/TEXT→string、
// DATE(3)→time.Time、ENUM/VARCHAR 中的状态字段如实保留为 string。
package types

import "time"

// ==================== Row struct（数据库表映射，列名 snake_case） ====================

// UserRow 对应 users 表。
type UserRow struct {
	ID           int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	Username     string    `db:"username" gorm:"uniqueIndex;type:varchar(64);not null"`
	PasswordHash string    `db:"password_hash" gorm:"type:varchar(255);not null"` // 敏感，绝不进日志
	Nick         string    `db:"nick" gorm:"type:varchar(64);not null"`
	Avatar       string    `db:"avatar" gorm:"type:varchar(255);not null"`
	Email        string    `db:"email" gorm:"type:varchar(128);not null"`
	Phone        string    `db:"phone" gorm:"type:varchar(32);not null"`
	Extra        *string   `db:"extra" gorm:"type:text"`                // TEXT，可空
	SessionDays  *int64    `db:"session_days" gorm:"type:int unsigned"` // 可空：nil=用服务端默认
	CreatedAt    time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// CompanyRow 对应 companies 表。
type CompanyRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	Name      string    `db:"name" gorm:"type:varchar(128);not null"`
	Code      string    `db:"code" gorm:"uniqueIndex;type:varchar(32);not null"`
	OwnerID   int64     `db:"owner_id" gorm:"index;type:bigint unsigned;not null"`
	Avatar    string    `db:"avatar" gorm:"type:varchar(255);not null;default:''"` // 公司 logo（图片 URL，可空=默认）
	JobEnabled bool     `db:"job_enabled" gorm:"type:tinyint(1);not null;default:0"` // 是否启用职位模块（默认关闭）
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// CompanyMemberRow 对应 company_members 表（联合主键 company_id+user_id）。
type CompanyMemberRow struct {
	CompanyID     int64     `db:"company_id" gorm:"primaryKey;type:bigint unsigned;not null"`
	UserID        int64     `db:"user_id" gorm:"primaryKey;index;type:bigint unsigned;not null"`
	Role          string    `db:"role" gorm:"type:enum('owner','admin','member');not null;default:member"` // owner|admin|member
	PositionID    *int64    `db:"position_id" gorm:"index;type:bigint unsigned"`                           // 绑定职位（jobs.id），可空=未绑定
	PositionExtra *string   `db:"position_extra" gorm:"type:varchar(64)"`                                  // 兼任标记，如"兼任"
	JoinedAt      time.Time `db:"joined_at" gorm:"type:datetime;not null"`
}

// DepartmentRow 对应 departments 表。
type DepartmentRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	Name      string    `db:"name" gorm:"type:varchar(64);not null"`
	ParentID  *int64    `db:"parent_id" gorm:"index;type:bigint unsigned"` // 可空：顶级部门
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// DepartmentMemberRow 对应 department_members 表。
type DepartmentMemberRow struct {
	DepartmentID int64     `db:"department_id" gorm:"primaryKey;type:bigint unsigned;not null"`
	UserID       int64     `db:"user_id" gorm:"primaryKey;index;type:bigint unsigned;not null"`
	JoinedAt     time.Time `db:"joined_at" gorm:"type:datetime;not null"`
}

// GroupRow 对应 groups 表。company_id 可空（NULL 表示无公司，对齐 sequelize allowNull）。
type GroupRow struct {
	ID           int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID    *int64    `db:"company_id" gorm:"index;type:bigint unsigned"` // nil=无公司
	DepartmentID *int64    `db:"department_id" gorm:"index;type:bigint unsigned"`
	Name         string    `db:"name" gorm:"type:varchar(64);not null"`
	Code         string    `db:"code" gorm:"uniqueIndex;type:varchar(32);not null"`
	OwnerID      int64     `db:"owner_id" gorm:"index;type:bigint unsigned;not null"`
	CreatedAt    time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// GroupMemberRow 对应 group_members 表。
type GroupMemberRow struct {
	GroupID    int64      `db:"group_id" gorm:"primaryKey;type:bigint unsigned;not null"`
	UserID     int64      `db:"user_id" gorm:"primaryKey;index;type:bigint unsigned;not null"`
	Role       string     `db:"role" gorm:"type:enum('owner','admin','member');not null;default:member"` // owner|admin|member
	JoinedAt   time.Time  `db:"joined_at" gorm:"type:datetime;not null"`
	MutedUntil *time.Time `db:"muted_until" gorm:"type:datetime"` // 可空：禁言截止
}

// GroupNickRow 对应 group_nick 表：成员在某个群里的个人昵称（其他人看到的群内称呼）。
// 复合主键 (group_id, user_id)；nick 为空串表示清除自定义昵称、回落到 users.nick。
type GroupNickRow struct {
	GroupID   int64     `db:"group_id" gorm:"primaryKey;type:bigint unsigned;not null"`
	UserID    int64     `db:"user_id" gorm:"primaryKey;index;type:bigint unsigned;not null"`
	Nick      string    `db:"nick" gorm:"type:varchar(64);not null"`
	UpdatedAt time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// ConversationRow 对应 conversations 表。
type ConversationRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	Type      string    `db:"type" gorm:"type:enum('group','dm');not null"` // group|dm
	GroupID   *int64    `db:"group_id" gorm:"type:bigint unsigned"`
	DmUserA   *int64    `db:"dm_user_a" gorm:"type:bigint unsigned"`
	DmUserB   *int64    `db:"dm_user_b" gorm:"type:bigint unsigned"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// ConversationMemberRow 对应 conversation_members 表（timestamps:false）。
type ConversationMemberRow struct {
	ConversationID    int64      `db:"conversation_id" gorm:"primaryKey;type:bigint unsigned;not null"`
	UserID            int64      `db:"user_id" gorm:"primaryKey;type:bigint unsigned;not null"`
	Pinned            bool       `db:"pinned" gorm:"type:tinyint(1);not null;default:0"`
	LastMessageAt     *time.Time `db:"last_message_at" gorm:"type:datetime(3)"`
	LastPreview       *string    `db:"last_preview" gorm:"type:varchar(255)"`
	Unread            int64      `db:"unread" gorm:"type:int;not null;default:0"`
	LastReadMessageID *int64     `db:"last_read_message_id" gorm:"type:bigint unsigned"`
}

// MessageRow 对应 messages 表。
type MessageRow struct {
	ID             int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	ConversationID int64      `db:"conversation_id" gorm:"index;type:bigint unsigned;not null"`
	FromID         int64      `db:"from_id" gorm:"type:bigint unsigned;not null"`
	Kind           string     `db:"kind" gorm:"type:enum('text','image','file','video','audio','folder','proxy_card','expense_card','advance_card','attendance_card');not null;default:text"` // text|image|video|audio|file|folder|proxy_card|expense_card|advance_card|attendance_card
	Content        string     `db:"content" gorm:"type:text;not null"`
	FileID         string     `db:"file_id" gorm:"type:char(36);index"` // 关联文件记录 UUID；文本/文件夹消息为空
	EmojiKey       string     `db:"emoji_key" gorm:"type:varchar(64);index"` // 自定义表情 key；非表情消息为空
	EmojiPacketID  string     `db:"emoji_packet_id" gorm:"type:varchar(64);index"` // 所属表情包 id；非表情消息为空
	DeletedAt      *time.Time `db:"deleted_at" gorm:"type:datetime(3)"`  // 软删除标记
	CreatedAt      time.Time  `db:"created_at" gorm:"type:datetime;not null"`
}

// FileRow 对应 files 表（UUID 主键）。
type FileRow struct {
	UUID      string    `db:"uuid" gorm:"primaryKey;type:char(36);not null"`
	Filename  string    `db:"filename" gorm:"type:varchar(255);not null"`
	Mime      string    `db:"mime" gorm:"type:varchar(128);not null"`
	Size      int64     `db:"size" gorm:"type:bigint unsigned;not null;default:0"`
	Storage   string    `db:"storage" gorm:"type:enum('local','ftp');not null;default:local"` // local|ftp
	URL       string    `db:"url" gorm:"type:varchar(512);not null"`
	Hash      string    `db:"hash" gorm:"type:char(64);index"`
	UsingFileID string  `db:"using_file_id" gorm:"type:char(36);index"` // 引用记录指向的实体文件记录 UUID；实体记录为空
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// FriendRow 对应 friends 表（user_a<user_b 约定，联合主键）。
type FriendRow struct {
	UserA     int64     `db:"user_a" gorm:"primaryKey;type:bigint unsigned;not null"`
	UserB     int64     `db:"user_b" gorm:"primaryKey;type:bigint unsigned;not null"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// FriendRequestRow 对应 friend_requests 表（好友申请：from→to，状态 pending/accepted/rejected）。
type FriendRequestRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	FromID    int64     `db:"from_id" gorm:"index;type:bigint unsigned;not null"`
	ToID      int64     `db:"to_id" gorm:"index;type:bigint unsigned;not null"`
	Status    string    `db:"status" gorm:"type:enum('pending','accepted','rejected');not null;default:pending"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// CompanyInvitationRow 对应 company_invitations 表。
type CompanyInvitationRow struct {
	ID           int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID    int64      `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	UserID       int64      `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	DepartmentID *int64     `db:"department_id" gorm:"index;type:bigint unsigned"`
	InvitedBy    int64      `db:"invited_by" gorm:"index;type:bigint unsigned;not null"`
	Code         string     `db:"code" gorm:"uniqueIndex;type:varchar(32);not null"`
	ExpiresAt    *time.Time `db:"expires_at" gorm:"type:datetime(3)"`
	Status       string     `db:"status" gorm:"type:enum('pending','accepted','declined','expired');not null;default:pending"` // pending|accepted|declined|expired
	CreatedAt    time.Time  `db:"created_at" gorm:"type:datetime;not null"`
}

// GroupInvitationRow 对应 group_invitations 表。
type GroupInvitationRow struct {
	ID        int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	GroupID   int64      `db:"group_id" gorm:"index;type:bigint unsigned;not null"`
	UserID    int64      `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	InvitedBy int64      `db:"invited_by" gorm:"index;type:bigint unsigned;not null"`
	Code      string     `db:"code" gorm:"uniqueIndex;type:varchar(32);not null"`
	ExpiresAt *time.Time `db:"expires_at" gorm:"type:datetime(3)"`
	Status    string     `db:"status" gorm:"type:enum('pending','accepted','declined','expired');not null;default:pending"` // pending|accepted|declined|expired
	CreatedAt time.Time  `db:"created_at" gorm:"type:datetime;not null"`
}

// MemberProfileRow 对应 member_profiles 表（仅 updatedAt，无 createdAt）。
type MemberProfileRow struct {
	CompanyID    int64     `db:"company_id" gorm:"primaryKey;type:bigint unsigned;not null"`
	UserID       int64     `db:"user_id" gorm:"primaryKey;type:bigint unsigned;not null"`
	RealName     string    `db:"real_name" gorm:"type:varchar(64);not null"`
	IDCard       string    `db:"id_card" gorm:"type:varchar(64);not null"`
	BankCard     string    `db:"bank_card" gorm:"type:varchar(64);not null"`
	ResumeURL    string    `db:"resume_url" gorm:"type:varchar(512);not null"`
	PortfolioURL string    `db:"portfolio_url" gorm:"type:varchar(512);not null"`
	UpdatedAt    time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// SessionRow 对应 sessions 表（多端登录会话）。
type SessionRow struct {
	ID           int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	UserID       int64     `db:"user_id" gorm:"type:bigint unsigned;not null"`
	TokenHash    string    `db:"token_hash" gorm:"uniqueIndex;type:char(64);not null"`
	Device       string    `db:"device" gorm:"type:varchar(128);not null"`
	IP           string    `db:"ip" gorm:"type:varchar(64);not null"`
	Location     string    `db:"location" gorm:"type:varchar(128);not null"`
	ExpiresAt    time.Time `db:"expires_at" gorm:"type:datetime(3);not null"`
	LastActiveAt time.Time `db:"last_active_at" gorm:"type:datetime(3);not null"`
	CreatedAt    time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// MailConfigRow 对应 mail_configs 表。
type MailConfigRow struct {
	ID          int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID   *int64    `db:"company_id" gorm:"index;type:bigint unsigned"` // nil=主配置（全局）
	Email       string    `db:"email" gorm:"type:varchar(128);not null"`
	DisplayName string    `db:"display_name" gorm:"type:varchar(128);not null"`
	Host        string    `db:"host" gorm:"type:varchar(255);not null"`
	Port        int64     `db:"port" gorm:"type:int unsigned;not null;default:465"`
	Secure      bool      `db:"secure" gorm:"type:tinyint(1);not null;default:1"`
	User        string    `db:"user" gorm:"type:varchar(128);not null"`
	Password    string    `db:"password" gorm:"type:varchar(255);not null"` // 敏感
	IsDefault   bool      `db:"is_default" gorm:"type:tinyint(1);not null;default:0"`
	Enabled     bool      `db:"enabled" gorm:"type:tinyint(1);not null;default:1"`
	Priority    int64     `db:"priority" gorm:"type:int;not null;default:100"`
	CreatedAt   time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// ServerAdminRow 对应 server_admins 表（SERVER_ADMIN 持久化，重启保留）。
// 后台 admin:setServerAdmin 增删；判定=环境种子(config.ServerAdmins) ∪ 本表，表为权威。
type ServerAdminRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	Username  string    `db:"username" gorm:"uniqueIndex;type:varchar(64);not null"` // 小写存储，判定不区分大小写
	CreatedBy int64     `db:"created_by" gorm:"type:bigint unsigned;not null;default:0"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// HolidayRow 对应 holidays 表。
type HolidayRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	Date      string    `db:"date" gorm:"uniqueIndex;type:varchar(10);not null"` // YYYY-MM-DD 唯一
	Name      string    `db:"name" gorm:"type:varchar(64);not null"`
	Type      string    `db:"type" gorm:"type:enum('legal','workday','custom');not null;default:legal"` // legal|workday|custom
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// ProjectRow 对应 projects 表。
type ProjectRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	Name      string    `db:"name" gorm:"type:varchar(64);not null"`
	PmID      int64     `db:"pm_id" gorm:"index;type:bigint unsigned;not null"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// ProjectMemberRow 对应 project_members 表。
type ProjectMemberRow struct {
	ProjectID int64     `db:"project_id" gorm:"primaryKey;type:bigint unsigned;not null"`
	UserID    int64     `db:"user_id" gorm:"primaryKey;index;type:bigint unsigned;not null"`
	Role      string    `db:"role" gorm:"type:enum('pm','leader','member');not null;default:member"` // pm|leader|member
	JoinedAt  time.Time `db:"joined_at" gorm:"type:datetime;not null"`
}

// TaskRow 对应 tasks 表。
type TaskRow struct {
	ID             int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID      int64      `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	ProjectID      *int64     `db:"project_id" gorm:"index;type:bigint unsigned"`
	Title          string     `db:"title" gorm:"type:varchar(128);not null"`
	Description    string     `db:"description" gorm:"type:text;not null"`
	StartTime      time.Time  `db:"start_time" gorm:"type:datetime(3);not null"`
	DueTime        time.Time  `db:"due_time" gorm:"type:datetime(3);not null"`
	CompletedTime  *time.Time `db:"completed_time" gorm:"type:datetime(3)"`
	Status         string     `db:"status" gorm:"type:enum('created','in_progress','completed','pending_extension','extended','overdue');not null;default:created"`
	IsOverdue      bool       `db:"is_overdue" gorm:"type:tinyint(1);not null;default:0"`
	ReminderYellow int64      `db:"reminder_yellow" gorm:"type:int unsigned;not null;default:2"`
	ReminderRed    int64      `db:"reminder_red" gorm:"type:int unsigned;not null;default:1"`
	Images         string     `db:"images" gorm:"type:text;not null"` // JSON 字符串数组
	CreatedBy      int64      `db:"created_by" gorm:"index;type:bigint unsigned;not null"`
	CreatedAt      time.Time  `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt      time.Time  `db:"updated_at" gorm:"type:datetime;not null"`
}

// TaskAssignmentRow 对应 task_assignments 表。
type TaskAssignmentRow struct {
	ID          int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	TaskID      int64      `db:"task_id" gorm:"index;type:bigint unsigned;not null"`
	UserID      int64      `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	Content     string     `db:"content" gorm:"type:text;not null"`
	Status      string     `db:"status" gorm:"type:enum('created','in_progress','completed');not null;default:created"` // created|in_progress|completed
	CompletedAt *time.Time `db:"completed_at" gorm:"type:datetime(3)"`
	CreatedAt   time.Time  `db:"created_at" gorm:"type:datetime;not null"`
}

// TaskCommentRow 对应 task_comments 表。
type TaskCommentRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	TaskID    int64     `db:"task_id" gorm:"index;type:bigint unsigned;not null"`
	UserID    int64     `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	Content   string    `db:"content" gorm:"type:text;not null"`
	Images    *string   `db:"images" gorm:"type:text"` // JSON 附件数组，可空
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// TaskIssueRow 对应 task_issues 表。
type TaskIssueRow struct {
	ID         int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	TaskID     int64      `db:"task_id" gorm:"index;type:bigint unsigned;not null"`
	UserID     int64      `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	Title      string     `db:"title" gorm:"type:varchar(128);not null"`
	Content    string     `db:"content" gorm:"type:text;not null"`
	Status     string     `db:"status" gorm:"type:enum('open','resolved');not null;default:open"` // open|resolved
	ResolvedAt *time.Time `db:"resolved_at" gorm:"type:datetime(3)"`
	CreatedAt  time.Time  `db:"created_at" gorm:"type:datetime;not null"`
}

// TaskStatusLogRow 对应 task_status_logs 表。
type TaskStatusLogRow struct {
	ID         int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	TaskID     int64     `db:"task_id" gorm:"index;type:bigint unsigned;not null"`
	UserID     int64     `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	FromStatus string    `db:"from_status" gorm:"type:varchar(32);not null"`
	ToStatus   string    `db:"to_status" gorm:"type:enum('created','in_progress','completed','pending_extension','extended','overdue');not null"`
	Note       string    `db:"note" gorm:"type:text;not null"`
	CreatedAt  time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// TaskExtensionRow 对应 task_extensions 表。
type TaskExtensionRow struct {
	ID               int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	TaskID           int64      `db:"task_id" gorm:"index;type:bigint unsigned;not null"`
	UserID           int64      `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	RequestedDueTime time.Time  `db:"requested_due_time" gorm:"type:datetime(3);not null"`
	Reason           string     `db:"reason" gorm:"type:text;not null"`
	Status           string     `db:"status" gorm:"type:enum('pending','approved','rejected');not null;default:pending"` // pending|approved|rejected
	DecidedBy        *int64     `db:"decided_by" gorm:"type:bigint unsigned"`
	DecidedAt        *time.Time `db:"decided_at" gorm:"type:datetime(3)"`
	CreatedAt        time.Time  `db:"created_at" gorm:"type:datetime;not null"`
}

// RequirementRow 对应 requirements 表。
type RequirementRow struct {
	ID            int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID     int64      `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	ProjectID     *int64     `db:"project_id" gorm:"index;type:bigint unsigned"`
	Code          string     `db:"code" gorm:"type:varchar(32);not null"`
	Title         string     `db:"title" gorm:"type:varchar(128);not null"`
	Description   string     `db:"description" gorm:"type:text;not null"`
	Category      string     `db:"category" gorm:"type:varchar(32);not null;default:uncategorized"`
	Priority      string     `db:"priority" gorm:"type:varchar(32);not null;default:middle"`
	Status        string     `db:"status" gorm:"type:varchar(32);not null;default:planning"`
	HandlerID     *int64     `db:"handler_id" gorm:"index;type:bigint unsigned"`
	CreatorID     int64      `db:"creator_id" gorm:"index;type:bigint unsigned;not null"`
	StartTime     time.Time  `db:"start_time" gorm:"type:datetime(3);not null"`
	DueTime       time.Time  `db:"due_time" gorm:"type:datetime(3);not null"`
	CompletedTime *time.Time `db:"completed_time" gorm:"type:datetime(3)"`
	CreatedAt     time.Time  `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt     time.Time  `db:"updated_at" gorm:"type:datetime;not null"`
}

// BugRow 对应 bugs 表。
type BugRow struct {
	ID            int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID     int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	ProjectID     *int64    `db:"project_id" gorm:"index;type:bigint unsigned"`
	RequirementID *int64    `db:"requirement_id" gorm:"index;type:bigint unsigned"`
	Code          string    `db:"code" gorm:"type:varchar(32);not null"`
	Title         string    `db:"title" gorm:"type:varchar(128);not null"`
	Description   string    `db:"description" gorm:"type:text;not null"`
	Severity      string    `db:"severity" gorm:"type:varchar(32);not null;default:normal"`
	Priority      string    `db:"priority" gorm:"type:varchar(32);not null;default:middle"`
	Status        string    `db:"status" gorm:"type:varchar(32);not null;default:pending"`
	HandlerID     *int64    `db:"handler_id" gorm:"index;type:bigint unsigned"`
	CreatorID     int64     `db:"creator_id" gorm:"index;type:bigint unsigned;not null"`
	FoundVersion  string    `db:"found_version" gorm:"type:varchar(64);not null"`
	CreatedAt     time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt     time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// PlanRow 对应 plans 表。
type PlanRow struct {
	ID          int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID   int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	ProjectID   *int64    `db:"project_id" gorm:"index;type:bigint unsigned"`
	Name        string    `db:"name" gorm:"type:varchar(128);not null"`
	Description string    `db:"description" gorm:"type:text;not null"`
	StartTime   time.Time `db:"start_time" gorm:"type:datetime(3);not null"`
	DueTime     time.Time `db:"due_time" gorm:"type:datetime(3);not null"`
	Status      string    `db:"status" gorm:"type:varchar(32);not null;default:not_started"`
	CreatorID   int64     `db:"creator_id" gorm:"index;type:bigint unsigned;not null"`
	CreatedAt   time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt   time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// DocumentRow 对应 documents 表（TAPD 项目文档）。
type DocumentRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	ProjectID *int64    `db:"project_id" gorm:"index;type:bigint unsigned"`
	Title     string    `db:"title" gorm:"type:varchar(128);not null"`
	Content   string    `db:"content" gorm:"type:text;not null"`
	CreatorID int64     `db:"creator_id" gorm:"index;type:bigint unsigned;not null"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// WikiPageRow 对应 wiki_pages 表。
type WikiPageRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	ProjectID *int64    `db:"project_id" gorm:"index;type:bigint unsigned"`
	Title     string    `db:"title" gorm:"type:varchar(128);not null"`
	Content   string    `db:"content" gorm:"type:text;not null"`
	CreatorID int64     `db:"creator_id" gorm:"index;type:bigint unsigned;not null"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// RequirementLinkRow 对应 requirement_links 表（需求-任务关联）。
type RequirementLinkRow struct {
	ID            int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID     int64     `db:"company_id" gorm:"type:bigint unsigned;not null"`
	RequirementID int64     `db:"requirement_id" gorm:"index;type:bigint unsigned;not null"`
	TaskID        int64     `db:"task_id" gorm:"index;type:bigint unsigned;not null"`
	UserID        int64     `db:"user_id" gorm:"type:bigint unsigned;not null"`
	CreatedAt     time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// AfdianOrderRow 对应 afdian_orders 表。
// 注意：这张表不在项目自带的 mochioa.sql 里（那里只有另一张 pay_orders），
// 但代码一直在读写它；AutoMigrate 会按本结构体把缺失的表建出来。
type AfdianOrderRow struct {
	ID            int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	OutTradeNo    string    `db:"out_trade_no" gorm:"uniqueIndex;type:varchar(64);not null"`
	CustomOrderID string    `db:"custom_order_id" gorm:"type:varchar(64);not null"`
	PlanID        string    `db:"plan_id" gorm:"type:varchar(64);not null"`
	PlanTitle     string    `db:"plan_title" gorm:"type:varchar(255);not null"`
	Title         string    `db:"title" gorm:"type:varchar(255);not null"`
	Month         int64     `db:"month" gorm:"type:int;not null;default:0"`
	Amount        string    `db:"amount" gorm:"type:varchar(32);not null"`
	ShowAmount    string    `db:"show_amount" gorm:"type:varchar(32);not null"`
	Status        int64     `db:"status" gorm:"type:int;not null;default:0"`
	Remark        string    `db:"remark" gorm:"type:text;not null"`
	RedeemID      string    `db:"redeem_id" gorm:"type:varchar(64);not null"`
	ProductType   int64     `db:"product_type" gorm:"type:int;not null;default:0"`
	Discount      string    `db:"discount" gorm:"type:varchar(32);not null"`
	BuyerUserID   string    `db:"buyer_user_id" gorm:"type:varchar(64);not null"`
	BuyerName     string    `db:"buyer_name" gorm:"type:varchar(128);not null"`
	BuyerAvatar   string    `db:"buyer_avatar" gorm:"type:varchar(512);not null"`
	CreateTime    time.Time `db:"create_time" gorm:"type:datetime;not null"` // 爱发电回调下单时间（落库转 DATETIME，输出侧转回 unix 秒）
	SkuDetail     string    `db:"sku_detail" gorm:"type:text;not null"`
	Raw           string    `db:"raw" gorm:"type:text;not null"`
	CreatedAt     time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// ReportTemplateRow 对应 report_templates 表（日报/周报模板，公司隔离；admin/owner 维护）。
type ReportTemplateRow struct {
	ID          int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID   int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	Name        string    `db:"name" gorm:"type:varchar(100);not null"`
	Description string    `db:"description" gorm:"type:varchar(500);not null;default:''"`
	Sections    string    `db:"sections" gorm:"type:text;not null"` // JSON 字符串数组（如 "[\"今日完成\",\"明日计划\"]"）
	CreatedBy   int64     `db:"created_by" gorm:"index;type:bigint unsigned;not null"`
	CreatedAt   time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt   time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// ReportRow 对应 reports 表（日报/周报，公司+成员隔离）。
// 联合唯一索引 idx_report_period(company_id,user_id,type,period_date) 保证一人一周期一条。
type ReportRow struct {
	ID         int64  `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID  int64  `db:"company_id" gorm:"uniqueIndex:idx_report_period;index;type:bigint unsigned;not null"`
	UserID     int64  `db:"user_id" gorm:"uniqueIndex:idx_report_period;index;type:bigint unsigned;not null"`
	Type       string `db:"type" gorm:"uniqueIndex:idx_report_period;index;type:varchar(16);not null"`        // daily|weekly
	PeriodDate string `db:"period_date" gorm:"uniqueIndex:idx_report_period;index;type:varchar(16);not null"` // YYYY-MM-DD：日报=当天，周报=本周周一
	Title      string `db:"title" gorm:"type:varchar(200);not null;default:''"`
	Content    string `db:"content" gorm:"type:text;not null"`
	TemplateID int64  `db:"template_id" gorm:"type:bigint unsigned;not null;default:0"`
	// RecipientIDs 接收人 user_id 数组，落库为 JSON 字符串（如 "[1,2]"）；"[]"=未发送给任何人。
	// 注意：MySQL 8 的 JSON 列不允许带字面 DEFAULT（Error 1101），也不能 not null 无 default
	// （老表 ALTER 补列会失败）；故只声明 type:json 可空。写入侧永远落 encodeRecipients 的结果
	// （空数组写 "[]" 而非 NULL），读取侧 decodeRecipients 对 NULL/空串/损坏兜底返回 []。
	RecipientIDs string     `db:"recipient_ids" gorm:"type:json"`
	Submitted    bool       `db:"submitted" gorm:"type:tinyint(1);not null;default:0"`
	SubmittedAt  *time.Time `db:"submitted_at" gorm:"type:datetime(3);index"` // 可空：未提交
	CreatedAt    time.Time  `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt    time.Time  `db:"updated_at" gorm:"type:datetime;not null"`
}

// AttendanceRequestRow 对应 attendance_requests 表（考勤申请：补卡/请假/调休，公司隔离）。
// 无唯一约束：同一人可多次发起。审批流 pending → approved/rejected（admin/owner 审批）。
type AttendanceRequestRow struct {
	ID            int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID     int64      `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	UserID        int64      `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	Type          string     `db:"type" gorm:"type:varchar(16);not null"`                   // make_up|leave|comp_time
	Status        string     `db:"status" gorm:"type:varchar(16);not null;default:pending"` // pending|approved|rejected
	PunchTime     *string    `db:"punch_time" gorm:"type:datetime"`                         // 补卡实际时刻（可跨天到次日凌晨，如 2026-10-28 02:00 补 10-27 的下班卡）
	MakeupDate    *string    `db:"makeup_date" gorm:"type:date"`                            // 补卡目标日期（被补那天，可空=NULL；独立发起补卡/请假/加班等无目标日期时为空，不落 '' 否则 DATE 列报错）
	MakeupSlot    string     `db:"makeup_slot" gorm:"type:varchar(8)"`                      // 补卡槽位：work(补上班)|off(补下班)，空=独立发起按时刻邻近判定
	LeaveType     *string    `db:"leave_type" gorm:"type:varchar(32)"`                      // 请假类型
	CompType      *string    `db:"comp_type" gorm:"type:varchar(32)"`                       // 调休类型
	StartTime     *time.Time `db:"start_time" gorm:"type:datetime(3)"`                      // 可空：补卡无区间
	EndTime       *time.Time `db:"end_time" gorm:"type:datetime(3)"`
	DurationHours *float64   `db:"duration_hours" gorm:"type:float"` // 可空：时长（小时）
	Reason        string     `db:"reason" gorm:"type:text;not null"` // HTML 富文本
	ApproverID    *int64     `db:"approver_id" gorm:"type:bigint unsigned"`
	ApprovalNote  *string    `db:"approval_note" gorm:"type:text"` // 驳回理由
	ApprovedAt    *time.Time `db:"approved_at" gorm:"type:datetime(3)"`
	// ApproverIDs/CcIDs 是创建时按公司审批流配置的快照（JSON 数组字符串）。
	// JSON 列一律可空、无 default（MySQL 8 禁止 JSON 列字面 DEFAULT，Error 1101）；
	// 写入侧空数组落 "[]"，读取侧 NULL/空兜底 []。
	ApproverIDs   string    `db:"approver_ids" gorm:"type:json"`
	CcIDs         string    `db:"cc_ids" gorm:"type:json"`
	CcViewedIDs   string    `db:"cc_viewed_ids" gorm:"type:json"`                           // 抄送人已读 id 集合（JSON 数组），查询引用列、AutoMigrate 据此建列
	NotifyStopped bool      `db:"notify_stopped" gorm:"type:tinyint(1);not null;default:0"` // 主动停止循环提醒
	CreatedAt     time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt     time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// ExpenseRequestRow 对应 expenses 表（报销申请，公司隔离）。
// category 报销类型；amount 金额（decimal(12,2)）；evidence 凭证图片 URL JSON 数组。
// 无唯一约束：同一人可多次发起。审批流 pending → approved/rejected。
type ExpenseRequestRow struct {
	ID            int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID     int64      `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	UserID        int64      `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	Category      string     `db:"category" gorm:"type:varchar(32);not null"` // 报销类型
	Amount        float64    `db:"amount" gorm:"type:decimal(12,2);not null"` // 金额
	Reason        string     `db:"reason" gorm:"type:text;not null"`          // HTML 富文本事由
	Evidence      string     `db:"evidence" gorm:"type:json"`                 // 凭证图片 URL JSON 数组
	Status        string     `db:"status" gorm:"type:varchar(16);not null;default:pending"`
	ApproverID    *int64     `db:"approver_id" gorm:"type:bigint unsigned"`
	ApprovalNote  *string    `db:"approval_note" gorm:"type:text"`
	ApprovedAt    *time.Time `db:"approved_at" gorm:"type:datetime(3)"`
	ApproverIDs   string     `db:"approver_ids" gorm:"type:json"`
	CcIDs         string     `db:"cc_ids" gorm:"type:json"`
	CcViewedIDs   string     `db:"cc_viewed_ids" gorm:"type:json"`
	NotifyStopped bool       `db:"notify_stopped" gorm:"type:tinyint(1);not null;default:0"`
	CreatedAt     time.Time  `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt     time.Time  `db:"updated_at" gorm:"type:datetime;not null"`
}

// AdvanceRequestRow 对应 advances 表（备用金申请，公司隔离）。
// 字段与 ExpenseRequestRow 完全同构：category 备用金类型；amount 金额；reason 富文本 HTML；
// evidence 凭证附件 URL JSON 数组。审批流 pending → approved/rejected。
type AdvanceRequestRow struct {
	ID            int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID     int64      `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	UserID        int64      `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	Category      string     `db:"category" gorm:"type:varchar(32);not null"`
	Amount        float64    `db:"amount" gorm:"type:decimal(12,2);not null"`
	Reason        string     `db:"reason" gorm:"type:text;not null"`
	Evidence      string     `db:"evidence" gorm:"type:json"`
	Status        string     `db:"status" gorm:"type:varchar(16);not null;default:pending"`
	ApproverID    *int64     `db:"approver_id" gorm:"type:bigint unsigned"`
	ApprovalNote  *string    `db:"approval_note" gorm:"type:text"`
	ApprovedAt    *time.Time `db:"approved_at" gorm:"type:datetime(3)"`
	ApproverIDs   string     `db:"approver_ids" gorm:"type:json"`
	CcIDs         string     `db:"cc_ids" gorm:"type:json"`
	CcViewedIDs   string     `db:"cc_viewed_ids" gorm:"type:json"`
	NotifyStopped bool       `db:"notify_stopped" gorm:"type:tinyint(1);not null;default:0"`
	CreatedAt     time.Time  `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt     time.Time  `db:"updated_at" gorm:"type:datetime;not null"`
}

// CheckinRow 对应 checkins 表（打卡记录，公司隔离）。无唯一约束：一天可多次打卡，
// 前端用当天 count>=2 判断「上下班正常」。
type CheckinRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	UserID    int64     `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	CheckDate string    `db:"check_date" gorm:"type:date;not null;index"`  // YYYY-MM-DD（服务端本地今天）
	CheckTime time.Time `db:"check_time" gorm:"type:datetime(3);not null"` // 打卡时刻
	IP        *string   `db:"ip" gorm:"type:varchar(64)"`                  // 可空
	MAC       *string   `db:"mac" gorm:"type:varchar(64)"`                 // 可空
	// 打卡时的排班规则快照：历史判定用打卡当时规则，管理员后续改规则不影响历史。
	// std_start/std_end 为 datetime 列，写入完整 "YYYY-MM-DD HH:MM:SS"（生产列即 datetime）；空写 NULL。
	StdStart      *string `db:"std_start" gorm:"type:datetime"`
	StdEnd        *string `db:"std_end" gorm:"type:datetime"`
	GraceLateMin  int64   `db:"grace_late_min" gorm:"type:int;not null;default:0"`
	GraceEarlyMin int64   `db:"grace_early_min" gorm:"type:int;not null;default:0"`
	// state 位掩码（每条记录类型）：1=上班 2=下班 4=缺卡 8=补卡 16=请假 32=调休；单条只含一类型位，补卡=卡类型|8(补上班=9/补下班=10)。
	State     int64     `db:"state" gorm:"type:int;not null;default:0"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// CompanyCheckinSettingsRow 对应 company_checkin_settings 表（公司级打卡白名单，一公司一条）。
// mac/ip_whitelist 为 JSON 字符串数组（如 ["AA:BB:CC:DD:EE:FF"]）；空数组=该类别不限制。
// JSON 列一律可空、无 default（MySQL 8 禁止 JSON 列字面 DEFAULT，Error 1101）；写入侧空数组落 "[]"。
type CompanyCheckinSettingsRow struct {
	ID           int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID    int64     `db:"company_id" gorm:"uniqueIndex;type:bigint unsigned;not null"`
	MacEnabled   bool      `db:"mac_enabled" gorm:"type:tinyint;not null;default:0"` // 只允许指定 MAC 打卡开关
	MacWhitelist string    `db:"mac_whitelist" gorm:"type:json"`
	IpWhitelist  string    `db:"ip_whitelist" gorm:"type:json"`
	// NoPunchUserIds 免打卡用户 id 列表（JSON 字符串数组，元素为 user id 的十进制字符串）。
	// 被列入的用户 checkin:list 逐日状态按正常打卡算，不判迟到/早退/缺卡异常。
	NoPunchUserIds string    `db:"no_punch_user_ids" gorm:"type:json"`
	CreatedAt      time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt      time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// CompanyCheckinRulesRow 对应 company_checkin_rules 表（公司打卡排班规则，一公司一行）。
// week_rules/alt_rule 为 TEXT(JSON 字符串)，写入侧由 db 层 marshal，读取侧反序列化。
type CompanyCheckinRulesRow struct {
	ID              int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID       int64     `db:"company_id" gorm:"uniqueIndex;type:bigint unsigned;not null"`
	Mode            string    `db:"mode" gorm:"type:varchar(16);not null;default:standard"` // standard|sixday|nosleep|bigsmall
	GraceLateMin    int64     `db:"grace_late_min" gorm:"type:int;not null;default:0"`
	GraceEarlyMin   int64     `db:"grace_early_min" gorm:"type:int;not null;default:0"`
	WeekRules       string    `db:"week_rules" gorm:"type:text"`                // JSON：7 项 {dow,start,end,rest}
	AltRule         *string   `db:"alt_rule" gorm:"type:text"`                  // JSON：大小周交替日 {dow,altStart,altEnd}，可空
	OffworkDeadline string    `db:"offwork_deadline" gorm:"type:time;not null"` // 已弃用：下班窗口统一为「下班 +8 小时」，不再读取此值；列保留存 "00:00:00"
	CreatedAt       time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt       time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// CompanyApprovalCcRow 对应 company_approval_cc 表：公司默认审批抄送人（一公司可多条，user_id 唯一）。
// 发起审批时默认带出（可在审批页替换/清空，非强制）；仅公司 owner/admin 可增删改。
type CompanyApprovalCcRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID int64     `db:"company_id" gorm:"type:bigint unsigned;not null;uniqueIndex:uk_company_user"`
	UserID    int64     `db:"user_id" gorm:"type:bigint unsigned;not null;uniqueIndex:uk_company_user"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// CompanyApprovalApproverRow 对应 company_approval_approver 表：公司级审批人名单（一公司可多条，user_id 唯一）。
// 语义：名单内成员在本公司所有审批（考勤/报销/垫付/上网申请）中均具备审批资格；
// 公司 owner/admin 与全局 server admin 恒可审批，不依赖本名单。仅公司 owner/admin 可增删改。
type CompanyApprovalApproverRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID int64     `db:"company_id" gorm:"type:bigint unsigned;not null;uniqueIndex:uk_company_approver_user"`
	UserID    int64     `db:"user_id" gorm:"type:bigint unsigned;not null;uniqueIndex:uk_company_approver_user"`
	CreatedBy int64     `db:"created_by" gorm:"type:bigint unsigned;not null;default:0"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// username 全局唯一；secret 仅批准/创建时返回一次，列表/详情视图绝不带出。
// ProxyAccountRow 对应 proxy_accounts 表（出网代理账号，公司隔离）。
// username 全局唯一；secret 仅批准/创建时返回一次，列表/详情视图绝不带出。
type ProxyAccountRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	Username  string    `db:"username" gorm:"type:varchar(64);not null;uniqueIndex"`
	Secret    string    `db:"secret" gorm:"type:varchar(64);not null"`
	ExpiresAt time.Time `db:"expires_at" gorm:"type:datetime(3);not null"`            // 到期自动失效（起始时间 + DurationSeconds 秒的派生镜像）
	DurationSeconds int64  `db:"duration_seconds" gorm:"type:bigint unsigned;not null;default:0"` // 本次开通时长（秒）；过期判断 = 现在 > 起始时间 + DurationSeconds
	Status    string    `db:"status" gorm:"type:varchar(16);not null;default:active"` // active|disabled
	Note      *string   `db:"note" gorm:"type:varchar(200)"`
	CreatedBy int64     `db:"created_by" gorm:"index;type:bigint unsigned;not null"`
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// ProxyAccessRequestRow 对应 proxy_access_requests 表（上网申请审批）。
// JSON 列 approver_ids/cc_ids 为创建/续期时按公司 internet 审批流的快照（type:json 可空无 default）。
type ProxyAccessRequestRow struct {
	ID            int64      `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID     int64      `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	UserID        int64      `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	Status        string     `db:"status" gorm:"type:varchar(16);not null;default:pending"` // pending|approved|rejected|renew_pending
	Note          *string    `db:"note" gorm:"type:varchar(200)"`
	AccountID     *int64     `db:"account_id" gorm:"index;type:bigint unsigned"` // 批准时回填
	ApproverIDs   string     `db:"approver_ids" gorm:"type:json"`
	CcIDs         string     `db:"cc_ids" gorm:"type:json"`
	CcViewedIDs   string     `db:"cc_viewed_ids" gorm:"type:json"`
	NotifyStopped bool       `db:"notify_stopped" gorm:"type:tinyint(1);not null;default:0"` // 主动停止循环提醒，查询引用列、AutoMigrate 据此建列
	ApproverID    *int64     `db:"approver_id" gorm:"type:bigint unsigned"`
	ApprovalNote  *string    `db:"approval_note" gorm:"type:text"`
	ApprovedAt    *time.Time `db:"approved_at" gorm:"type:datetime(3)"`
	ExpiresAt     *time.Time `db:"expires_at" gorm:"type:datetime(3)"` // 批准时 起始时间 + DurationSeconds 秒的派生镜像
	DurationSeconds int64    `db:"duration_seconds" gorm:"type:bigint unsigned;not null;default:0"` // 本次申请时长（秒）；过期判断 = 现在 > 起始时间 + DurationSeconds
	CreatedAt     time.Time  `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt     time.Time  `db:"updated_at" gorm:"type:datetime;not null"`
}

// AssetRow 对应 assets 表（公司资产）。code 公司内唯一，按 日期+当日序号 生成（AS20261017-001）。
type AssetRow struct {
	ID        int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	Code      string    `db:"code" gorm:"type:varchar(32);not null"`
	Name      string    `db:"name" gorm:"type:varchar(128);not null"`
	Price     float64   `db:"price" gorm:"type:decimal(10,2);not null;default:0"`
	AssetType string    `db:"asset_type" gorm:"type:varchar(16);not null"`              // purchase/rent/borrow
	Status    string    `db:"status" gorm:"type:varchar(16);not null;default:in_stock"` // in_stock/out
	CreatedAt time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// AssetFlowRow 对应 asset_flows 表（资产流转记录，只增不改）。
type AssetFlowRow struct {
	ID         int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID  int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	AssetID    int64     `db:"asset_id" gorm:"index;type:bigint unsigned;not null"`
	FlowType   string    `db:"flow_type" gorm:"type:varchar(32);not null"` // in_*/out_*
	Direction  string    `db:"direction" gorm:"type:varchar(8);not null"`  // in/out
	OperatorID int64     `db:"operator_id" gorm:"index;type:bigint unsigned;not null"`
	RelatedTo  *string   `db:"related_to" gorm:"type:varchar(128)"`
	Note       *string   `db:"note" gorm:"type:text"`
	CreatedAt  time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// JobRow 对应 jobs 表（公司职位，管理员自定义，无唯一约束）。
type JobRow struct {
	ID          int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	CompanyID   int64     `db:"company_id" gorm:"index;type:bigint unsigned;not null"`
	Name        string    `db:"name" gorm:"type:varchar(64);not null"`
	Description *string   `db:"description" gorm:"type:varchar(200)"`
	Enabled     bool      `db:"enabled" gorm:"type:tinyint;not null;default:1"`
	SortOrder   int64     `db:"sort_order" gorm:"type:int;not null;default:0"`
	CreatedAt   time.Time `db:"created_at" gorm:"type:datetime;not null"`
	UpdatedAt   time.Time `db:"updated_at" gorm:"type:datetime;not null"`
}

// DeviceAssetRow 对应 device_assets 表（登录过的设备资产历史）。
// 以稳定机器码（主板 ID/SN + CPU 混合哈希）为唯一键；仅存结构化分段，无冗余概览/时间列。
type DeviceAssetRow struct {
	ID          int64  `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	MachineCode string `db:"machine_code" gorm:"uniqueIndex;type:varchar(64);not null"`
	Hostname    string `db:"hostname" gorm:"type:varchar(128)"`
	OS          string `db:"os" gorm:"type:varchar(128)"`
	Board       string `db:"board" gorm:"type:varchar(128)"`
	MEM         string `db:"mem" gorm:"type:varchar(128)"`
	// LoginHistory 累积登录记录 JSON：[{ userId, username, lastLoginDate, ip }]
	LoginHistory string `db:"login_history" gorm:"type:text"`
	// CPUs/GPUs/MACs/NetDevices 硬件明细 JSON 数组；DiskList 为 [{ name, size }]。
	CPUs       string `db:"cpus" gorm:"column:cpus;type:text"`
	GPUs       string `db:"gpus" gorm:"column:gpus;type:text"`
	MACs       string `db:"macs" gorm:"column:macs;type:text"`
	DiskList   string `db:"disk_list" gorm:"column:disk_list;type:text"`
	NetDevices string `db:"net_devices" gorm:"column:net_devices;type:text"`
}

// ---- 表名映射：GORM 的 AutoMigrate 依赖它，查询侧仍统一用 Table("...") 显式指定。 ----

func (UserRow) TableName() string                   { return "users" }
func (CompanyRow) TableName() string                { return "companies" }
func (CompanyMemberRow) TableName() string          { return "company_members" }
func (DepartmentRow) TableName() string             { return "departments" }
func (DepartmentMemberRow) TableName() string       { return "department_members" }
func (GroupRow) TableName() string                  { return "groups" }
func (GroupMemberRow) TableName() string            { return "group_members" }
func (GroupNickRow) TableName() string              { return "group_nick" }
func (ConversationRow) TableName() string           { return "conversations" }
func (ConversationMemberRow) TableName() string     { return "conversation_members" }
func (MessageRow) TableName() string                { return "messages" }
func (FileRow) TableName() string                   { return "files" }
func (FriendRow) TableName() string                 { return "friends" }
func (FriendRequestRow) TableName() string           { return "friend_requests" }
func (CompanyInvitationRow) TableName() string      { return "company_invitations" }
func (GroupInvitationRow) TableName() string        { return "group_invitations" }
func (MemberProfileRow) TableName() string          { return "member_profiles" }
func (SessionRow) TableName() string                { return "sessions" }
func (MailConfigRow) TableName() string             { return "mail_configs" }
func (HolidayRow) TableName() string                { return "holidays" }
func (ProjectRow) TableName() string                { return "projects" }
func (ServerAdminRow) TableName() string            { return "server_admins" }
func (ProjectMemberRow) TableName() string          { return "project_members" }
func (TaskRow) TableName() string                   { return "tasks" }
func (TaskAssignmentRow) TableName() string         { return "task_assignments" }
func (TaskCommentRow) TableName() string            { return "task_comments" }
func (TaskIssueRow) TableName() string              { return "task_issues" }
func (TaskStatusLogRow) TableName() string          { return "task_status_logs" }
func (TaskExtensionRow) TableName() string          { return "task_extensions" }
func (RequirementRow) TableName() string            { return "requirements" }
func (BugRow) TableName() string                    { return "bugs" }
func (PlanRow) TableName() string                   { return "plans" }
func (DocumentRow) TableName() string               { return "documents" }
func (WikiPageRow) TableName() string               { return "wiki_pages" }
func (RequirementLinkRow) TableName() string        { return "requirement_links" }
func (AfdianOrderRow) TableName() string            { return "afdian_orders" }
func (ReportTemplateRow) TableName() string         { return "report_templates" }
func (ReportRow) TableName() string                 { return "reports" }
func (AttendanceRequestRow) TableName() string      { return "attendance_requests" }
func (ExpenseRequestRow) TableName() string         { return "expenses" }
func (AdvanceRequestRow) TableName() string         { return "advances" }
func (CheckinRow) TableName() string                { return "checkins" }
func (CompanyCheckinSettingsRow) TableName() string { return "company_checkin_settings" }
func (CompanyCheckinRulesRow) TableName() string    { return "company_checkin_rules" }
func (CompanyApprovalCcRow) TableName() string      { return "company_approval_cc" }
func (CompanyApprovalApproverRow) TableName() string { return "company_approval_approver" }
func (ProxyAccountRow) TableName() string           { return "proxy_accounts" }
func (ProxyAccessRequestRow) TableName() string     { return "proxy_access_requests" }
func (AssetRow) TableName() string                  { return "assets" }
func (AssetFlowRow) TableName() string              { return "asset_flows" }
func (JobRow) TableName() string                    { return "jobs" }
func (DeviceAssetRow) TableName() string            { return "device_assets" }
func (EmojiPacketRow) TableName() string           { return "emoji_packets" }
func (EmojiRow) TableName() string                  { return "emojis" }

// ==================== 负载 struct（序列化给客户端，对应 types.ts） ====================

// User 是对外用户视图（不含密码散列）。
type User struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	Nick        string `json:"nick"`
	Avatar      string `json:"avatar"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	Extra       string `json:"extra"`
	SessionDays *int64 `json:"sessionDays"` // null=用服务端默认
	CreatedAt   string `json:"createdAt"`
}

// UserWithPassword 是带密码散列的内部用户记录（仅服务端使用，绝不外泄）。
type UserWithPassword struct {
	User
	PasswordHash string `json:"-"`
}

// CompanyRole 公司内角色。
type CompanyRole = string

// GroupRole 群内角色。
type GroupRole = string

// Company 公司。
type Company struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Code       string `json:"code"`
	OwnerID    int64  `json:"ownerId"`
	Avatar     string `json:"avatar"` // 公司 logo（图片 URL，可空=默认）
	JobEnabled bool   `json:"jobEnabled"` // 是否启用职位模块（默认关闭）
	CreatedAt  string `json:"createdAt"`
}

// Member 公司成员（联表用户信息）。
type Member struct {
	CompanyID int64   `json:"companyId"`
	UserID    int64   `json:"userId"`
	Role      string  `json:"role"`
	JoinedAt  string  `json:"joinedAt"`
	Username  *string `json:"username,omitempty"`
	Nick      *string `json:"nick,omitempty"`
	Avatar    *string `json:"avatar,omitempty"`
	Phone     *string `json:"phone,omitempty"`
	Extra     *string `json:"extra,omitempty"`
	Location  *string `json:"location,omitempty"`
	Online    *bool   `json:"online,omitempty"` // presence 填充
	ServerAdmin *bool `json:"serverAdmin,omitempty"` // 全局 server admin 标记（选人/判定豁免用）
}

// Membership 用户所持公司摘要。
type Membership struct {
	Company Company `json:"company"`
	Role    string  `json:"role"`
}

// Department 部门。
type Department struct {
	ID        int64  `json:"id"`
	CompanyID int64  `json:"companyId"`
	Name      string `json:"name"`
	ParentID  *int64 `json:"parentId"`
	CreatedAt string `json:"createdAt"`
}

// DepartmentMember 部门成员。
type DepartmentMember struct {
	DepartmentID int64   `json:"departmentId"`
	UserID       int64   `json:"userId"`
	JoinedAt     string  `json:"joinedAt"`
	Phone        *string `json:"phone,omitempty"`
	Extra        *string `json:"extra,omitempty"`
	Location     *string `json:"location,omitempty"`
	Username     *string `json:"username,omitempty"`
	Nick         *string `json:"nick,omitempty"`
	Avatar       *string `json:"avatar,omitempty"`
	Online       *bool   `json:"online,omitempty"`
	ServerAdmin  *bool   `json:"serverAdmin,omitempty"` // 全局 server admin 标记（选人/判定豁免用）
}

// Group 群。
type Group struct {
	ID           int64  `json:"id"`
	CompanyID    int64  `json:"companyId"`
	DepartmentID *int64 `json:"departmentId"`
	Name         string `json:"name"`
	Code         string `json:"code"`
	OwnerID      int64  `json:"ownerId"`
	CreatedAt    string `json:"createdAt"`
}

// GroupMember 群成员。
type GroupMember struct {
	GroupID    int64   `json:"groupId"`
	UserID     int64   `json:"userId"`
	Role       string  `json:"role"`
	JoinedAt   string  `json:"joinedAt"`
	MutedUntil *string `json:"mutedUntil,omitempty"`
	Username   *string `json:"username,omitempty"`
	Nick       *string `json:"nick,omitempty"`
	Avatar     *string `json:"avatar,omitempty"`
	Online     *bool   `json:"online,omitempty"`
}

// ConversationType 对话类型。
type ConversationType = string

// ChatKind 消息种类。
type ChatKind = string

// Conversation 对话。
type Conversation struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	GroupID   *int64 `json:"groupId"`
	DmUserA   *int64 `json:"dmUserA"`
	DmUserB   *int64 `json:"dmUserB"`
	CreatedAt string `json:"createdAt"`
}

// ConversationMember 会话成员的个人状态。
type ConversationMember struct {
	ConversationID int64   `json:"conversationId"`
	UserID         int64   `json:"userId"`
	Pinned         bool    `json:"pinned"`
	LastMessageAt  *string `json:"lastMessageAt"`
	LastPreview    *string `json:"lastPreview"`
	Unread         int64   `json:"unread"`
}

// ReadReceipt 单条已读回执。
type ReadReceipt struct {
	UserID            int64  `json:"userId"`
	LastReadMessageID *int64 `json:"lastReadMessageId"`
}

// ConversationItem 对话列表条目。
type ConversationItem struct {
	ConversationID int64         `json:"conversationId"`
	Type           string        `json:"type"`
	GroupID        *int64        `json:"groupId"`
	DmUserID       *int64        `json:"dmUserId"`
	Pinned         bool          `json:"pinned"`
	LastMessageAt  *string       `json:"lastMessageAt"`
	LastPreview    *string       `json:"lastPreview"`
	Unread         int64         `json:"unread"`
	ReadReceipts   []ReadReceipt `json:"readReceipts"`
}

// ChatMessage 消息。
type ChatMessage struct {
	ID             string `json:"id"`
	ConversationID int64  `json:"conversationId"`
	Type           string `json:"type"`
	FromID         int64  `json:"fromId"`
	Nick           string `json:"nick"`
	Avatar         string `json:"avatar,omitempty"`
	Kind           string `json:"kind"`
	Content        string `json:"content"`
	FileID         string `json:"fileId,omitempty"`
	// 自定义表情引用：EmojiKey + EmojiPacketID 定位服务端表情；缺失时回退按普通图片 URL 渲染。
	EmojiKey      string `json:"emojiKey,omitempty"`
	EmojiPacketID string `json:"emojiPacketId,omitempty"`
	Ts            int64  `json:"ts"`
	// Mentions 被 @ 的用户 id 列表；MentionAll 标记 @全体成员。
	Mentions  []int64 `json:"mentions,omitempty"`
	MentionAll bool   `json:"mentionAll,omitempty"`
}

// FileRecord 上传文件记录。
type FileRecord struct {
	UUID        string `json:"uuid"`
	Filename    string `json:"filename"`
	Mime        string `json:"mime"`
	Size        int64  `json:"size"`
	Storage     string `json:"storage"`
	URL         string `json:"url"`
	Hash        string `json:"hash,omitempty"`
	UsingFileID string `json:"usingFileId,omitempty"`
	CreatedAt   string `json:"createdAt"`
}

// EmojiPacketRow 对应 emoji_packets 表（表情包：收藏包或 zip 表情包）。
// 包级 checksum（zip 整包 sha256）用于安装前去重：命中则跳过并直接返回已有包。
type EmojiPacketRow struct {
	ID         int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	UserID     int64     `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	PacketID   string    `db:"packet_id" gorm:"uniqueIndex;type:varchar(64);not null"`
	PacketName string    `db:"packet_name" gorm:"type:varchar(128);not null;default:''"`
	Source     string    `db:"source" gorm:"type:enum('favorite','package');not null;default:favorite"`
	Checksum   string    `db:"checksum" gorm:"type:char(64);index"`
	EmojiCount int64     `db:"emoji_count" gorm:"type:bigint unsigned;not null;default:0"`
	CreatedAt  time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// EmojiRow 对应 emojis 表（自定义表情收藏/表情包）。
// 磁盘文件落在 <File.Dir>/emoji/<PacketID>/<Filename>，URL 复用 /files/ 静态下载。
type EmojiRow struct {
	ID         int64     `db:"id" gorm:"primaryKey;autoIncrement;type:bigint unsigned;not null"`
	UserID     int64     `db:"user_id" gorm:"index;type:bigint unsigned;not null"`
	PacketID   string    `db:"packet_id" gorm:"index;type:varchar(64);not null"`
	PacketName string    `db:"packet_name" gorm:"type:varchar(128);not null;default:''"`
	EmojiKey   string    `db:"emoji_key" gorm:"type:varchar(64);not null"`
	Filename   string    `db:"filename" gorm:"type:varchar(255);not null"`
	URL        string    `db:"url" gorm:"type:varchar(512);not null"`
	Mime       string    `db:"mime" gorm:"type:varchar(128);not null;default:''"`
	Size       int64     `db:"size" gorm:"type:bigint unsigned;not null;default:0"`
	Hash       string    `db:"hash" gorm:"type:char(64);index"`
	Source     string    `db:"source" gorm:"type:enum('favorite','package');not null;default:favorite"` // favorite=单张收藏 package=zip 表情包
	CreatedAt  time.Time `db:"created_at" gorm:"type:datetime;not null"`
}

// EmojiItem 单个表情对外结构。
type EmojiItem struct {
	ID       int64  `json:"id"`
	Key      string `json:"key"`
	Filename string `json:"filename"`
	URL      string `json:"url"`
	Mime     string `json:"mime"`
	Size     int64  `json:"size"`
}

// EmojiPacket 表情包（收藏包或 zip 表情包）分组对外结构。
type EmojiPacket struct {
	PacketID   string      `json:"packetId"`
	PacketName string     `json:"packetName"`
	Source     string      `json:"source"`
	Emojis     []EmojiItem `json:"emojis"`
}

// EmojiInput 入库前的单个表情（由收藏复制或 zip 解压解析得到）。
type EmojiInput struct {
	Key      string
	Filename string
	URL      string
	Mime     string
	Size     int64
	Hash     string
}

// Friend 好友。
type Friend struct {
	UserID   int64  `json:"userId"`
	Username string `json:"username"`
	Nick     string `json:"nick"`
	Avatar   string `json:"avatar"`
	AddedAt  string `json:"addedAt"`
}

// FriendRequest 好友申请（带申请人信息）。
type FriendRequest struct {
	ID        int64  `json:"id"`
	FromID    int64  `json:"fromId"`
	FromName  string `json:"fromName"`
	FromNick  string `json:"fromNick"`
	FromAvatar string `json:"fromAvatar"`
	Status    string `json:"status"`
	CreatedAt string `json:"createdAt"`
}

// InvitationStatus 邀请状态。
type InvitationStatus = string

// CompanyInvitation 公司入司邀请。
type CompanyInvitation struct {
	ID             int64   `json:"id"`
	CompanyID      int64   `json:"companyId"`
	CompanyName    string  `json:"companyName"`
	CompanyCode    string  `json:"companyCode"`
	UserID         int64   `json:"userId"`
	Username       string  `json:"username"`
	UserNick       string  `json:"userNick"`
	DepartmentID   *int64  `json:"departmentId"`
	DepartmentName *string `json:"departmentName"`
	InvitedBy      int64   `json:"invitedBy"`
	InviterNick    string  `json:"inviterNick"`
	Code           string  `json:"code"`
	ExpiresAt      *string `json:"expiresAt"`
	Status         string  `json:"status"`
	CreatedAt      string  `json:"createdAt"`
}

// GroupInvitation 入群邀请。
type GroupInvitation struct {
	ID          int64   `json:"id"`
	GroupID     int64   `json:"groupId"`
	GroupName   string  `json:"groupName"`
	UserID      int64   `json:"userId"`
	Username    string  `json:"username"`
	UserNick    string  `json:"userNick"`
	InvitedBy   int64   `json:"invitedBy"`
	InviterNick string  `json:"inviterNick"`
	Code        string  `json:"code"`
	ExpiresAt   *string `json:"expiresAt"`
	Status      string  `json:"status"`
	CreatedAt   string  `json:"createdAt"`
}

// MemberProfile 成员人事信息。
type MemberProfile struct {
	CompanyID    int64  `json:"companyId"`
	UserID       int64  `json:"userId"`
	RealName     string `json:"realName"`
	IDCard       string `json:"idCard"`
	BankCard     string `json:"bankCard"`
	ResumeURL    string `json:"resumeUrl"`
	PortfolioURL string `json:"portfolioUrl"`
	UpdatedAt    string `json:"updatedAt"`
}

// Session 登录会话（多端）。
type Session struct {
	ID           int64  `json:"id"`
	UserID       int64  `json:"userId"`
	TokenHash    string `json:"tokenHash"`
	Device       string `json:"device"`
	IP           string `json:"ip"`
	Location     string `json:"location"`
	CreatedAt    string `json:"createdAt"`
	ExpiresAt    string `json:"expiresAt"`
	LastActiveAt string `json:"lastActiveAt"`
}

// AfdianOrder 爱发电订单。
type AfdianOrder struct {
	ID            int64  `json:"id"`
	OutTradeNo    string `json:"outTradeNo"`
	CustomOrderID string `json:"customOrderId"`
	PlanID        string `json:"planId"`
	PlanTitle     string `json:"planTitle"`
	Title         string `json:"title"`
	Month         int64  `json:"month"`
	Amount        string `json:"amount"`
	ShowAmount    string `json:"showAmount"`
	Status        int64  `json:"status"`
	Remark        string `json:"remark"`
	RedeemID      string `json:"redeemId"`
	ProductType   int64  `json:"productType"`
	Discount      string `json:"discount"`
	BuyerUserID   string `json:"buyerUserId"`
	BuyerName     string `json:"buyerName"`
	BuyerAvatar   string `json:"buyerAvatar"`
	CreateTime    string `json:"createTime"`
	SkuDetail     string `json:"skuDetail"`
	Raw           string `json:"raw"`
	CreatedAt     string `json:"createdAt"`
}

// MailConfig 邮件发送配置。
type MailConfig struct {
	ID          int64  `json:"id"`
	CompanyID   *int64 `json:"companyId"` // nil=主配置（全局）
	Email       string `json:"email"`
	DisplayName string `json:"displayName"`
	Host        string `json:"host"`
	Port        int64  `json:"port"`
	Secure      bool   `json:"secure"`
	User        string `json:"user"`
	Password    string `json:"password"` // 敏感
	IsDefault   bool   `json:"isDefault"`
	Enabled     bool   `json:"enabled"`
	Priority    int64  `json:"priority"`
	CreatedAt   string `json:"createdAt"`
}

// HolidayType 假期类型。
type HolidayType = string

// Holiday 假期/工作日标记。
type Holiday struct {
	ID        int64  `json:"id"`
	Date      string `json:"date"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	CreatedAt string `json:"createdAt"`
}

// ProjectRole 项目内角色。
type ProjectRole = string

// Project 项目。
type Project struct {
	ID        int64  `json:"id"`
	CompanyID int64  `json:"companyId"`
	Name      string `json:"name"`
	PmID      int64  `json:"pmId"`
	CreatedAt string `json:"createdAt"`
}

// ProjectMember 项目成员。
type ProjectMember struct {
	ProjectID int64  `json:"projectId"`
	UserID    int64  `json:"userId"`
	Role      string `json:"role"`
	JoinedAt  string `json:"joinedAt"`
}

// TaskStatus 任务状态。
type TaskStatus = string

// AssignmentStatus 分配状态。
type AssignmentStatus = string

// IssueStatus 任务问题状态。
type IssueStatus = string

// ExtensionStatus 延期申请状态。
type ExtensionStatus = string

// TaskItem 任务。
type TaskItem struct {
	ID             int64    `json:"id"`
	CompanyID      int64    `json:"companyId"`
	ProjectID      *int64   `json:"projectId"`
	Title          string   `json:"title"`
	Description    string   `json:"description"`
	StartTime      string   `json:"startTime"`
	DueTime        string   `json:"dueTime"`
	CompletedTime  *string  `json:"completedTime"`
	Status         string   `json:"status"`
	IsOverdue      bool     `json:"isOverdue"`
	ReminderYellow int64    `json:"reminderYellow"`
	ReminderRed    int64    `json:"reminderRed"`
	Images         []string `json:"images"`
	CreatedBy      int64    `json:"createdBy"`
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

// TaskAssignment 任务分配。
type TaskAssignment struct {
	ID          int64   `json:"id"`
	TaskID      int64   `json:"taskId"`
	UserID      int64   `json:"userId"`
	Content     string  `json:"content"`
	Status      string  `json:"status"`
	CompletedAt *string `json:"completedAt"`
	Username    *string `json:"username,omitempty"`
	Nick        *string `json:"nick,omitempty"`
	Avatar      *string `json:"avatar,omitempty"`
}

// TaskAttachmentKind 任务附件种类。
type TaskAttachmentKind = string

// TaskAttachment 任务附件。
type TaskAttachment struct {
	Kind string `json:"kind"`
	URL  string `json:"url"`
	Name string `json:"name"`
}

// TaskComment 任务留言。
type TaskComment struct {
	ID          int64            `json:"id"`
	TaskID      int64            `json:"taskId"`
	UserID      int64            `json:"userId"`
	Content     string           `json:"content"`
	Attachments []TaskAttachment `json:"attachments"`
	CreatedAt   string           `json:"createdAt"`
	Username    *string          `json:"username,omitempty"`
	Nick        *string          `json:"nick,omitempty"`
	Avatar      *string          `json:"avatar,omitempty"`
}

// TaskIssue 任务问题。
type TaskIssue struct {
	ID         int64   `json:"id"`
	TaskID     int64   `json:"taskId"`
	UserID     int64   `json:"userId"`
	Title      string  `json:"title"`
	Content    string  `json:"content"`
	Status     string  `json:"status"`
	ResolvedAt *string `json:"resolvedAt"`
	CreatedAt  string  `json:"createdAt"`
	Username   *string `json:"username,omitempty"`
	Nick       *string `json:"nick,omitempty"`
	Avatar     *string `json:"avatar,omitempty"`
}

// TaskStatusLog 任务状态变更日志。
type TaskStatusLog struct {
	ID         int64   `json:"id"`
	TaskID     int64   `json:"taskId"`
	UserID     int64   `json:"userId"`
	FromStatus string  `json:"fromStatus"`
	ToStatus   string  `json:"toStatus"`
	Note       string  `json:"note"`
	CreatedAt  string  `json:"createdAt"`
	Username   *string `json:"username,omitempty"`
	Nick       *string `json:"nick,omitempty"`
}

// TaskExtension 任务延期申请。
type TaskExtension struct {
	ID               int64   `json:"id"`
	TaskID           int64   `json:"taskId"`
	UserID           int64   `json:"userId"`
	RequestedDueTime string  `json:"requestedDueTime"`
	Reason           string  `json:"reason"`
	Status           string  `json:"status"`
	DecidedBy        *int64  `json:"decidedBy"`
	DecidedAt        *string `json:"decidedAt"`
	CreatedAt        string  `json:"createdAt"`
	Username         *string `json:"username,omitempty"`
	Nick             *string `json:"nick,omitempty"`
}

// TaskDetail 任务详情（任务+分配+留言+问题+延期+状态日志）。
type TaskDetail struct {
	Task        TaskItem         `json:"task"`
	Assignments []TaskAssignment `json:"assignments"`
	Comments    []TaskComment    `json:"comments"`
	Issues      []TaskIssue      `json:"issues"`
	Extensions  []TaskExtension  `json:"extensions"`
	Logs        []TaskStatusLog  `json:"logs"`
}

// RequirementStatus 需求状态。
type RequirementStatus = string

// Requirement 需求。
type Requirement struct {
	ID            int64   `json:"id"`
	CompanyID     int64   `json:"companyId"`
	ProjectID     *int64  `json:"projectId"`
	Code          string  `json:"code"`
	Title         string  `json:"title"`
	Description   string  `json:"description"`
	Category      string  `json:"category"`
	Priority      string  `json:"priority"`
	Status        string  `json:"status"`
	HandlerID     *int64  `json:"handlerId"`
	CreatorID     int64   `json:"creatorId"`
	StartTime     string  `json:"startTime"`
	DueTime       string  `json:"dueTime"`
	CompletedTime *string `json:"completedTime"`
	LinkedTaskIDs []int64 `json:"linkedTaskIds"`
	CreatedAt     string  `json:"createdAt"`
	UpdatedAt     string  `json:"updatedAt"`
	HandlerName   *string `json:"handlerName,omitempty"`
	CreatorName   *string `json:"creatorName,omitempty"`
}

// BugStatus 缺陷状态。
type BugStatus = string

// Bug 缺陷。
type Bug struct {
	ID            int64   `json:"id"`
	CompanyID     int64   `json:"companyId"`
	ProjectID     *int64  `json:"projectId"`
	RequirementID *int64  `json:"requirementId"`
	Code          string  `json:"code"`
	Title         string  `json:"title"`
	Description   string  `json:"description"`
	Severity      string  `json:"severity"`
	Priority      string  `json:"priority"`
	Status        string  `json:"status"`
	HandlerID     *int64  `json:"handlerId"`
	CreatorID     int64   `json:"creatorId"`
	FoundVersion  string  `json:"foundVersion"`
	CreatedAt     string  `json:"createdAt"`
	UpdatedAt     string  `json:"updatedAt"`
	HandlerName   *string `json:"handlerName,omitempty"`
	CreatorName   *string `json:"creatorName,omitempty"`
}

// PlanStatus 计划状态。
type PlanStatus = string

// Plan 计划。
type Plan struct {
	ID          int64  `json:"id"`
	CompanyID   int64  `json:"companyId"`
	ProjectID   *int64 `json:"projectId"`
	Name        string `json:"name"`
	Description string `json:"description"`
	StartTime   string `json:"startTime"`
	DueTime     string `json:"dueTime"`
	Status      string `json:"status"`
	CreatorID   int64  `json:"creatorId"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

// ProjectDocument TAPD 文档。
type ProjectDocument struct {
	ID        int64  `json:"id"`
	CompanyID int64  `json:"companyId"`
	ProjectID *int64 `json:"projectId"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	CreatorID int64  `json:"creatorId"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// WikiPage TAPD Wiki 页面。
type WikiPage struct {
	ID        int64  `json:"id"`
	CompanyID int64  `json:"companyId"`
	ProjectID *int64 `json:"projectId"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	CreatorID int64  `json:"creatorId"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// DashboardStats 项目仪表盘聚合统计。
type DashboardStats struct {
	NewRequirement30d   int64            `json:"newRequirement30d"`
	OverdueRequirement  int64            `json:"overdueRequirement"`
	BugResolveRate      int64            `json:"bugResolveRate"`
	UnresolvedBug       int64            `json:"unresolvedBug"`
	RequirementByStatus map[string]int64 `json:"requirementByStatus"`
	BugBySeverity       map[string]int64 `json:"bugBySeverity"`
}

// MemberTrackItem 成员任务跟踪。
type MemberTrackItem struct {
	UserID     int64  `json:"userId"`
	Nick       string `json:"nick"`
	Username   string `json:"username"`
	Total      int64  `json:"total"`
	Completed  int64  `json:"completed"`
	InProgress int64  `json:"inProgress"`
	Overdue    int64  `json:"overdue"`
}

// Auth 是 socket 认证中间件写入连接的身份（对标 index.ts: socket.data.auth）。
// 认证放行后由中间件写入，handler 从 conn.Get("auth") 取出。
type Auth struct {
	ID            int64  `json:"id"`
	Username      string `json:"username"`
	Nick          string `json:"nick"`
	SessionID     int64  `json:"sessionId"`
	SessionDevice string `json:"sessionDevice"`
}

// ReportItem 日报/周报条目（查询时 LEFT JOIN users 补 nick/username）。
type ReportItem struct {
	ID           int64   `json:"id"`
	CompanyID    int64   `json:"companyId"`
	UserID       int64   `json:"userId"`
	Type         string  `json:"type"`       // daily|weekly
	PeriodDate   string  `json:"periodDate"` // YYYY-MM-DD
	Title        string  `json:"title"`
	Content      string  `json:"content"`
	TemplateID   int64   `json:"templateId"`
	RecipientIds []int64 `json:"recipientIds"` // 接收人 user_id 数组（空=未发送给任何人）
	Submitted    bool    `json:"submitted"`
	SubmittedAt  *string `json:"submittedAt"` // null=未提交
	CreatedAt    string  `json:"createdAt"`
	UpdatedAt    string  `json:"updatedAt"`
	Nick         string  `json:"nick"`
	Username     string  `json:"username"`
}

// ReportTemplate 报告模板（sections 为分节标题数组）。
type ReportTemplate struct {
	ID          int64    `json:"id"`
	CompanyID   int64    `json:"companyId"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Sections    []string `json:"sections"`
	CreatedBy   int64    `json:"createdBy"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

// ReportMemberStat 报告统计中的单成员行（admin/owner 看全员提交情况用）。
type ReportMemberStat struct {
	UserID          int64   `json:"userId"`
	Nick            string  `json:"nick"`
	Username        string  `json:"username"`
	SubmittedDays   int64   `json:"submittedDays"`
	MissingDays     int64   `json:"missingDays"`
	LastSubmittedAt *string `json:"lastSubmittedAt"` // null=从未提交
}

// AttendanceRequest 考勤申请（查询时 LEFT JOIN users 补 nick/username）。
type AttendanceRequest struct {
	ID            int64    `json:"id"`
	CompanyID     int64    `json:"companyId"`
	UserID        int64    `json:"userId"`
	Type          string   `json:"type"`   // make_up|leave|comp_time
	Status        string   `json:"status"` // pending|approved|rejected
	PunchTime     *string  `json:"punchTime"`
	MakeupDate    *string  `json:"makeupDate,omitempty"` // 补卡目标日期（被补那天），审批通过时据此落库；null=无
	MakeupSlot    string   `json:"makeupSlot"`           // 补卡槽位 work|off
	LeaveType     *string  `json:"leaveType"`
	CompType      *string  `json:"compType"`
	StartTime     *string  `json:"startTime"`
	EndTime       *string  `json:"endTime"`
	DurationHours *float64 `json:"durationHours"`
	Reason        string   `json:"reason"`
	ApproverID    *int64   `json:"approverId"`
	ApprovalNote  *string  `json:"approvalNote"`
	ApprovedAt    *string  `json:"approvedAt"`
	ApproverIDs   []int64  `json:"approverIds"` // 创建时按审批流配置的快照
	CcIDs         []int64  `json:"ccIds"`
	CcViewedIds   []int64  `json:"ccViewedIds,omitempty"` // 已查看该抄送的用户 id 快照
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
	Nick          string   `json:"nick"`
	Username      string   `json:"username"`
	NotifyStopped bool     `json:"notifyStopped"` // 业务通知循环提醒已停止
}

// ExpenseRequest 报销申请 JSON 视图（联表补发起人 nick/username）。
type ExpenseRequest struct {
	ID            int64    `json:"id"`
	CompanyID     int64    `json:"companyId"`
	UserID        int64    `json:"userId"`
	Category      string   `json:"category"` // 报销类型
	Amount        float64  `json:"amount"`   // 金额
	Reason        string   `json:"reason"`   // HTML 富文本事由
	Evidence      []string `json:"evidence"` // 凭证图片 URL
	Status        string   `json:"status"`   // pending|approved|rejected
	ApproverID    *int64   `json:"approverId"`
	ApprovalNote  *string  `json:"approvalNote"`
	ApprovedAt    *string  `json:"approvedAt"`
	ApproverIDs   []int64  `json:"approverIds"`
	CcIDs         []int64  `json:"ccIds"`
	CcViewedIds   []int64  `json:"ccViewedIds,omitempty"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
	Nick          string   `json:"nick"`
	Username      string   `json:"username"`
	NotifyStopped bool     `json:"notifyStopped"`
}

// AdvanceRequest 备用金申请 JSON 视图（联表补发起人 nick/username，同 ExpenseRequest 风格）。
type AdvanceRequest struct {
	ID            int64    `json:"id"`
	CompanyID     int64    `json:"companyId"`
	UserID        int64    `json:"userId"`
	Category      string   `json:"category"` // 备用金类型
	Amount        float64  `json:"amount"`   // 金额
	Reason        string   `json:"reason"`   // HTML 富文本事由
	Evidence      []string `json:"evidence"` // 凭证附件 URL
	Status        string   `json:"status"`   // pending|approved|rejected
	ApproverID    *int64   `json:"approverId"`
	ApprovalNote  *string  `json:"approvalNote"`
	ApprovedAt    *string  `json:"approvedAt"`
	ApproverIDs   []int64  `json:"approverIds"`
	CcIDs         []int64  `json:"ccIds"`
	CcViewedIds   []int64  `json:"ccViewedIds,omitempty"`
	CreatedAt     string   `json:"createdAt"`
	UpdatedAt     string   `json:"updatedAt"`
	Nick          string   `json:"nick"`
	Username      string   `json:"username"`
	NotifyStopped bool     `json:"notifyStopped"`
}

// CheckinItem 单条打卡记录（联表补发起人 nick/username）。
type CheckinItem struct {
	ID        int64   `json:"id"`
	CompanyID int64   `json:"companyId"`
	UserID    int64   `json:"userId"`
	CheckDate string  `json:"checkDate"`
	CheckTime string  `json:"checkTime"`
	IP        *string `json:"ip"`
	MAC       *string `json:"mac"`
	// 打卡时的排班规则快照（历史判定用，不受后续改规则影响）。
	StdStart      string `json:"stdStart"`
	StdEnd        string `json:"stdEnd"`
	GraceLateMin  int64  `json:"graceLateMin"`
	GraceEarlyMin int64  `json:"graceEarlyMin"`
	// state 位掩码（单条记录类型）：1=上班 2=下班 4=缺卡 8=补卡 16=请假 32=调休。
	State int64 `json:"state"`
	// label 逐条类型标签（展示用）：上班/下班/迟到/早退/补上班/补下班/请假/调休；老数据按当天位置兜底。
	Label     string `json:"label"`
	CreatedAt string `json:"createdAt"`
	Nick      string `json:"nick"`
	Username  string `json:"username"`
}

// OvertimeItem 某天已通过的加班申请（仅 approved 显示，绝不靠打卡时间晚推断加班）。
type OvertimeItem struct {
	StartTime     string  `json:"startTime"` // 完整 "YYYY-MM-DD HH:MM:SS"
	EndTime       string  `json:"endTime"`
	DurationHours float64 `json:"durationHours"`
}

// CheckinDay 某用户某一天的打卡聚合：date 倒序、组内按 check_time 升序。
type CheckinDay struct {
	Date      string         `json:"date"`
	Count     int64          `json:"count"`
	FirstTime string         `json:"firstTime"`
	LastTime  string         `json:"lastTime"`
	Status    string         `json:"status"` // rest|none|normal|late|early|late_early（服务端 computeDayStatus）
	Records   []CheckinItem  `json:"records"`
	Overtimes []OvertimeItem `json:"overtimes"` // 当天通过加班申请（approved & type=overtime）
}

// CheckinSettings 公司打卡白名单配置。
type CheckinSettings struct {
	ID             int64    `json:"id"`
	CompanyID      int64    `json:"companyId"`
	MacEnabled     bool     `json:"macEnabled"` // 只允许指定 MAC 打卡开关
	MacWhitelist   []string `json:"macWhitelist"`
	IpWhitelist    []string `json:"ipWhitelist"`
	NoPunchUserIds []string `json:"noPunchUserIds"` // 免打卡用户 id 列表
	CreatedAt      string   `json:"createdAt"`
	UpdatedAt      string   `json:"updatedAt"`
}

// ProxyAccountItem 代理账号列表/视图项；绝不含 secret（secret 仅批准/创建时一次性返回）。
type ProxyAccountItem struct {
	ID        int64   `json:"id"`
	CompanyID int64   `json:"companyId"`
	Username  string  `json:"username"`
	ExpiresAt string  `json:"expiresAt"`
	Status    string  `json:"status"`
	Note      *string `json:"note"`
	CreatedBy int64   `json:"createdBy"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}

// ProxyRequestItem 上网申请（联表补申请人 nick/username）。
type ProxyRequestItem struct {
	ID           int64   `json:"id"`
	CompanyID    int64   `json:"companyId"`
	UserID       int64   `json:"userId"`
	Nick         string  `json:"nick"`
	Username     string  `json:"username"`
	Status       string  `json:"status"` // pending|approved|rejected|renew_pending
	Note         *string `json:"note"`
	AccountID    *int64  `json:"accountId"`
	ApproverIDs  []int64 `json:"approverIds"`
	CcIDs        []int64 `json:"ccIds"`
	CcViewedIds  []int64 `json:"ccViewedIds,omitempty"`
	ApproverID   *int64  `json:"approverId"`
	ApprovalNote *string `json:"approvalNote"`
	ApprovedAt   *string `json:"approvedAt"`
	ExpiresAt    *string `json:"expiresAt"`
	DurationSeconds int64 `json:"durationSeconds"`
	DurationDays   int   `json:"durationDays"`
	CreatedAt    string  `json:"createdAt"`
	UpdatedAt    string  `json:"updatedAt"`
	// Account 嵌套账号连接信息（approved 且有账号时；否则 null）。本人 approved 随响应带 secret 供客户端自动接入；他人/审批人视图不带。
	Account *ProxyAccountView `json:"account"`
	// NotifyStopped 业务通知循环提醒已停止（处理或用户主动停止后 true）。
	NotifyStopped bool `json:"notifyStopped"`
}

// ProxyAccountView 出网账号连接视图（供客户端 SetProxy）。
type ProxyAccountView struct {
	ID        int64   `json:"id"`
	Host      string  `json:"host"`
	Port      int     `json:"port"` // 默认协议（http）端口，兼容旧客户端
	Type      string  `json:"type,omitempty"`        // http | socks5
	HTTPPort  int     `json:"httpPort,omitempty"`    // HTTP 代理端口（隧道内承载 HTTP/HTTPS）
	Socks5Port int    `json:"socks5Port,omitempty"`   // SOCKS5 端口（TCP + UDP）
	Username  string  `json:"username"`
	ExpiresAt *string `json:"expiresAt"`
	Password  *string `json:"password,omitempty"` // 仅本人 approved 时带（供客户端自动接入中间商，不做界面展示）
	// DNS 上游（来自容器环境变量，随下发给客户端 TUN；非凭据）。
	DnsPrimary    string `json:"dnsPrimary,omitempty"`    // 明文 DNS1（UDP）
	DnsSecondary  string `json:"dnsSecondary,omitempty"`  // 明文 DNS2（UDP 备用）
	DnsSecure     bool   `json:"dnsSecure,omitempty"`     // 是否启用加密 DNS（DoH）
	DnsSecureAddr string `json:"dnsSecureAddr,omitempty"` // 加密 DNS 地址/DoH URL
}

// AssetItem 资产视图。
type AssetItem struct {
	ID        int64   `json:"id"`
	CompanyID int64   `json:"companyId"`
	Code      string  `json:"code"`
	QRCode    string  `json:"qrCode"` // 二维码载荷：MOA-ASSET:<companyId>:<id>，客户端扫码解析后调 asset:get
	Name      string  `json:"name"`
	Price     float64 `json:"price"`
	AssetType string  `json:"assetType"`
	Status    string  `json:"status"`
	CreatedAt string  `json:"createdAt"`
	UpdatedAt string  `json:"updatedAt"`
}

// FlowItem 流转记录视图（联表补资产 code/name、经办人昵称、相关人昵称）。
type FlowItem struct {
	ID           int64   `json:"id"`
	CompanyID    int64   `json:"companyId"`
	AssetID      int64   `json:"assetId"`
	AssetCode    string  `json:"assetCode"`
	AssetName    string  `json:"assetName"`
	FlowType     string  `json:"flowType"`
	Direction    string  `json:"direction"`
	OperatorID   int64   `json:"operatorId"`
	OperatorNick string  `json:"operatorNick"`
	RelatedID    *int64  `json:"relatedId"`
	RelatedNick  *string `json:"relatedNick"`
	Note         *string `json:"note"`
	CreatedAt    string  `json:"createdAt"`
}

// JobItem 职位视图。
type JobItem struct {
	ID          int64   `json:"id"`
	CompanyID   int64   `json:"companyId"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Enabled     bool    `json:"enabled"`
	SortOrder   int64   `json:"sortOrder"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
}

// BindingItem 成员-职位绑定视图（联表用户昵称、部门、职位）。
type BindingItem struct {
	UserID         int64   `json:"userId"`
	Nick           string  `json:"nick"`
	Username       string  `json:"username"`
	DepartmentID   *int64  `json:"departmentId"`
	DepartmentName *string `json:"departmentName"`
	PositionID     *int64  `json:"positionId"`
	PositionName   *string `json:"positionName"`
	PositionExtra  *string `json:"positionExtra"`
}
