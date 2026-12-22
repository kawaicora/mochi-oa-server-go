// Package db 的 MySqlStore 剩余方法实现（对话、消息、文件、好友、邀请、人事、会话、爱发电、邮件、假期、任务、TAPD）。
//
// 本文件全部走 GORM（s.gorm），不再出现裸 SQL 字面量。
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"

	"mochi-oa-server-go/internal/types"
)

// gormNotFound 兼容 GORM 与 database/sql 两种「无记录」错误。
func gormNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, sql.ErrNoRows)
}

// ==================== 对话 ====================

// GetOrCreateGroupConversation 取群对话，不存在则按需创建（ownerId 入群）。
func (s *MySqlStore) GetOrCreateGroupConversation(ctx context.Context, groupID, ownerID int64) (*types.Conversation, error) {
	var r types.ConversationRow
	err := s.gorm.WithContext(ctx).Table("conversations").
		Where("type = ? AND group_id = ?", "group", groupID).
		Take(&r).Error
	if err == nil {
		c := rowToConversation(&r)
		return &c, nil
	}
	if !gormNotFound(err) {
		return nil, err
	}
	// 与旧实现一致：先插对话，再走 AddConversationMember（重复加入映射为 AlreadyExists）。
	nr := types.ConversationRow{Type: "group", GroupID: &groupID, CreatedAt: time.Now().UTC()}
	if err := s.gorm.WithContext(ctx).Table("conversations").Create(&nr).Error; err != nil {
		return nil, err
	}
	if ownerID != 0 {
		if err := s.AddConversationMember(ctx, nr.ID, ownerID); err != nil {
			return nil, err
		}
	}
	return s.GetConversationByID(ctx, nr.ID)
}

// GetOrCreateDmConversation 取两人私信对话（无序），不存在则创建并双向入列。
// 支持自己与自己（a==b，如"发消息给自己"）：会话仅入列一次成员，避免唯一键冲突。
func (s *MySqlStore) GetOrCreateDmConversation(ctx context.Context, a, b int64) (*types.Conversation, error) {
	x, y := a, b
	if x > y {
		x, y = y, x
	}
	var r types.ConversationRow
	err := s.gorm.WithContext(ctx).Table("conversations").
		Where("type = ? AND dm_user_a = ? AND dm_user_b = ?", "dm", x, y).
		Take(&r).Error
	if err == nil {
		c := rowToConversation(&r)
		return &c, nil
	}
	if !gormNotFound(err) {
		return nil, err
	}
	// 与旧实现一致：先插对话，再双向入列（重复加入映射为 AlreadyExists）。
	nr := types.ConversationRow{Type: "dm", DmUserA: &x, DmUserB: &y, CreatedAt: time.Now().UTC()}
	if err := s.gorm.WithContext(ctx).Table("conversations").Create(&nr).Error; err != nil {
		return nil, err
	}
	if err := s.AddConversationMember(ctx, nr.ID, x); err != nil {
		return nil, err
	}
	// 自己对自己：同一用户只入列一次，避免重复唯一键冲突。
	if y != x {
		if err := s.AddConversationMember(ctx, nr.ID, y); err != nil {
			return nil, err
		}
	}
	return s.GetConversationByID(ctx, nr.ID)
}

// GetConversationByID 取对话。
func (s *MySqlStore) GetConversationByID(ctx context.Context, id int64) (*types.Conversation, error) {
	var r types.ConversationRow
	err := s.gorm.WithContext(ctx).Table("conversations").Where("id = ?", id).Take(&r).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c := rowToConversation(&r)
	return &c, nil
}

// AddConversationMember 加入对话。
func (s *MySqlStore) AddConversationMember(ctx context.Context, conversationID, userID int64) error {
	member := map[string]any{
		"conversation_id": conversationID, "user_id": userID, "pinned": false, "unread": 0,
	}
	err := s.gorm.WithContext(ctx).Table("conversation_members").Create(member).Error
	if err != nil {
		if isUniqueErr(err) {
			return &AlreadyExistsError{Msg: "already in conversation"}
		}
		return err
	}
	return nil
}

// RemoveConversationMember 移出对话。
func (s *MySqlStore) RemoveConversationMember(ctx context.Context, conversationID, userID int64) error {
	res := s.gorm.WithContext(ctx).Table("conversation_members").
		Where("conversation_id = ? AND user_id = ?", conversationID, userID).
		Delete(nil)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return &NotFoundError{Msg: "not in conversation"}
	}
	return nil
}

// SetConversationPinned 设置置顶。
// 语义与原 SQL 一致：影响行数为 0（成员不存在 或 置顶值本就相同）→ NotFound。
func (s *MySqlStore) SetConversationPinned(ctx context.Context, conversationID, userID int64, pinned bool) error {
	res := s.gorm.WithContext(ctx).Table("conversation_members").
		Where("conversation_id = ? AND user_id = ?", conversationID, userID).
		Updates(map[string]any{"pinned": pinned})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return &NotFoundError{Msg: "not in conversation"}
	}
	return nil
}

// GetConversationMember 取会话成员状态。
func (s *MySqlStore) GetConversationMember(ctx context.Context, conversationID, userID int64) (*types.ConversationMember, error) {
	var m types.ConversationMemberRow
	err := s.gorm.WithContext(ctx).Table("conversation_members").
		Where("conversation_id = ? AND user_id = ?", conversationID, userID).
		Take(&m).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &types.ConversationMember{
		ConversationID: m.ConversationID, UserID: m.UserID, Pinned: m.Pinned, Unread: m.Unread,
	}
	if m.LastMessageAt != nil {
		ts := toIso(*m.LastMessageAt)
		out.LastMessageAt = &ts
	}
	out.LastPreview = m.LastPreview
	return out, nil
}

// listConversationRow ListConversations 的联表临时行。
type listConversationRow struct {
	ConversationID int64      `gorm:"column:conversation_id"`
	Pinned         bool       `gorm:"column:pinned"`
	LastMessageAt  *time.Time `gorm:"column:last_message_at"`
	LastPreview    *string    `gorm:"column:last_preview"`
	Unread         int64      `gorm:"column:unread"`
	Type           string     `gorm:"column:type"`
	GroupID        *int64     `gorm:"column:group_id"`
	DmUserA        *int64     `gorm:"column:dm_user_a"`
	DmUserB        *int64     `gorm:"column:dm_user_b"`
}

// ListConversations 对话列表：置顶优先，再按最新消息时间倒序。
func (s *MySqlStore) ListConversations(ctx context.Context, userID int64, typ string) ([]types.ConversationItem, error) {
	q := s.gorm.WithContext(ctx).Table("conversation_members m").
		Select("m.conversation_id, m.pinned, m.last_message_at, m.last_preview, m.unread, c.type, c.group_id, c.dm_user_a, c.dm_user_b").
		Joins("JOIN conversations c ON c.id = m.conversation_id").
		Where("m.user_id = ?", userID)
	if typ != "" {
		q = q.Where("c.type = ?", typ)
	}
	rows := []listConversationRow{}
	if err := q.Order("m.pinned DESC, m.last_message_at DESC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := []types.ConversationItem{}
	for _, m := range rows {
		var dmUserID *int64
		if m.Type == "dm" {
			if m.DmUserA != nil && m.DmUserB != nil {
				other := *m.DmUserA
				if other == userID {
					other = *m.DmUserB
				}
				dmUserID = &other
			}
		}
		var lastMsg *string
		if m.LastMessageAt != nil {
			t := toIso(*m.LastMessageAt)
			lastMsg = &t
		}
		receipts, err := s.GetReadReceipts(ctx, m.ConversationID)
		if err != nil {
			return nil, err
		}
		out = append(out, types.ConversationItem{
			ConversationID: m.ConversationID, Type: m.Type, GroupID: m.GroupID, DmUserID: dmUserID,
			Pinned: m.Pinned, LastMessageAt: lastMsg, LastPreview: m.LastPreview, Unread: m.Unread, ReadReceipts: receipts,
		})
	}
	return out, nil
}

// ==================== 消息 ====================

// SaveMessage 落库一条消息。
func (s *MySqlStore) SaveMessage(ctx context.Context, conversationID, fromID int64, kind, content, fileID, emojiKey, emojiPacketID string) (*types.ChatMessage, error) {
	row := map[string]any{
		"conversation_id":    conversationID,
		"from_id":            fromID,
		"kind":               kind,
		"content":            content,
		"file_id":            fileID,
		"emoji_key":          emojiKey,
		"emoji_packet_id":    emojiPacketID,
		"created_at":         time.Now().UTC(),
	}
	if err := s.gorm.WithContext(ctx).Table("messages").Create(row).Error; err != nil {
		return nil, err
	}
	var id int64
	if err := s.gorm.WithContext(ctx).Table("messages").
		Where("conversation_id = ? AND from_id = ? AND kind = ? AND content = ?", conversationID, fromID, kind, content).
		Order("id DESC").Limit(1).Pluck("id", &id).Error; err != nil {
		return nil, err
	}
	return s.GetMessage(ctx, conversationID, strconv.FormatInt(id, 10))
}

// ListMessages 拉取消息（最新在前，排除软删；beforeID 为上一批最旧消息的自增 id，按 id 游标分页）。
func (s *MySqlStore) ListMessages(ctx context.Context, conversationID, beforeID, limit int64) ([]types.ChatMessage, error) {
	if limit <= 0 {
		limit = 50
	}
	typ, err := s.conversationType(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	q := s.gorm.WithContext(ctx).Table("messages").
		Where("conversation_id = ? AND deleted_at IS NULL", conversationID)
	if beforeID > 0 {
		q = q.Where("id < ?", beforeID)
	}
	rows := []types.MessageRow{}
	if err := q.Order("id DESC").Limit(int(limit)).Find(&rows).Error; err != nil {
		return nil, err
	}
	out := []types.ChatMessage{}
	for _, r := range rows {
		out = append(out, types.ChatMessage{
			ID: fmt.Sprintf("%d", r.ID), ConversationID: r.ConversationID, Type: typ, FromID: r.FromID,
			Nick: "", Kind: r.Kind, Content: r.Content, FileID: r.FileID,
		EmojiKey: r.EmojiKey, EmojiPacketID: r.EmojiPacketID, Ts: r.CreatedAt.UnixMilli(),
		})
	}
	return out, nil
}

// GetMessage 取单条消息（含已删除）。
func (s *MySqlStore) GetMessage(ctx context.Context, conversationID int64, messageID string) (*types.ChatMessage, error) {
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return nil, nil
	}
	var r types.MessageRow
	err = s.gorm.WithContext(ctx).Table("messages").
		Where("id = ? AND conversation_id = ?", id, conversationID).
		Take(&r).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	typ, err := s.conversationType(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	return &types.ChatMessage{
		ID: fmt.Sprintf("%d", r.ID), ConversationID: r.ConversationID, Type: typ, FromID: r.FromID,
		Nick: "", Kind: r.Kind, Content: r.Content, FileID: r.FileID,
		EmojiKey: r.EmojiKey, EmojiPacketID: r.EmojiPacketID, Ts: r.CreatedAt.UnixMilli(),
	}, nil
}

// FindOwnMessageByContent 找本人在某会话的同内容消息（最新）。
func (s *MySqlStore) FindOwnMessageByContent(ctx context.Context, conversationID, userID int64, content string) (*types.ChatMessage, error) {
	var r types.MessageRow
	err := s.gorm.WithContext(ctx).Table("messages").
		Where("conversation_id = ? AND from_id = ? AND content = ? AND deleted_at IS NULL", conversationID, userID, content).
		Order("created_at DESC").Limit(1).Take(&r).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	typ, err := s.conversationType(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	return &types.ChatMessage{
		ID: fmt.Sprintf("%d", r.ID), ConversationID: r.ConversationID, Type: typ, FromID: r.FromID,
		Nick: "", Kind: r.Kind, Content: r.Content, FileID: r.FileID,
		EmojiKey: r.EmojiKey, EmojiPacketID: r.EmojiPacketID, Ts: r.CreatedAt.UnixMilli(),
	}, nil
}

// FindOwnMessageByContentGlobal 全局找本人同内容消息。
func (s *MySqlStore) FindOwnMessageByContentGlobal(ctx context.Context, userID int64, content string) (*types.ChatMessage, error) {
	var r types.MessageRow
	err := s.gorm.WithContext(ctx).Table("messages").
		Where("from_id = ? AND content = ? AND deleted_at IS NULL", userID, content).
		Order("created_at DESC").Limit(1).Take(&r).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	typ, err := s.conversationType(ctx, r.ConversationID)
	if err != nil {
		return nil, err
	}
	return &types.ChatMessage{
		ID: fmt.Sprintf("%d", r.ID), ConversationID: r.ConversationID, Type: typ, FromID: r.FromID,
		Nick: "", Kind: r.Kind, Content: r.Content, FileID: r.FileID,
		EmojiKey: r.EmojiKey, EmojiPacketID: r.EmojiPacketID, Ts: r.CreatedAt.UnixMilli(),
	}, nil
}

// SoftDeleteMessage 软删除（打 deleted_at）。
func (s *MySqlStore) SoftDeleteMessage(ctx context.Context, conversationID int64, messageID string) (bool, error) {
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return false, nil
	}
	res := s.gorm.WithContext(ctx).Table("messages").
		Where("id = ? AND conversation_id = ? AND deleted_at IS NULL", id, conversationID).
		Updates(map[string]any{"deleted_at": time.Now().UTC()})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// HardDeleteMessage 硬删除。
func (s *MySqlStore) HardDeleteMessage(ctx context.Context, conversationID int64, messageID string) (bool, error) {
	id, err := strconv.ParseInt(messageID, 10, 64)
	if err != nil {
		return false, nil
	}
	res := s.gorm.WithContext(ctx).Table("messages").
		Where("id = ? AND conversation_id = ?", id, conversationID).
		Delete(nil)
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// TouchConversation 更新某会话成员的最新消息/预览/未读（fromId 除外）。
func (s *MySqlStore) TouchConversation(ctx context.Context, conversationID, userID int64, preview string, fromID int64) error {
	if len(preview) > 200 {
		preview = preview[:200]
	}
	updates := map[string]any{
		"last_message_at": time.Now().UTC(),
		"last_preview":    preview,
	}
	if fromID != 0 && fromID != userID {
		updates["unread"] = gorm.Expr("unread + 1")
	}
	return s.gorm.WithContext(ctx).Table("conversation_members").
		Where("conversation_id = ? AND user_id = ?", conversationID, userID).
		Updates(updates).Error
}

// MarkRead 记录已读位置（只前进）并重算未读数；返回 (未读数, 实际生效的已读位置)。
//
// 语义（配合客户端「只有窗口可见且该条消息滚进可视区域才算已读」）：
//   - 已读位置只前进不后退：乱序上报、多端并用、以及滚动到中间时都不会把已读打回去；
//   - 未读 = 该会话中 id > 已读位置、不是自己发的、未被软删的消息数。
//     客户端上报的是「可视区里最大的消息 id」，所以只滚到中间时下方消息仍算未读，
//     不能像以前那样一律清零。
//   - lastReadMessageID 为 nil = 兼容旧客户端的「清未读」：等价于读到该会话最新一条。
func (s *MySqlStore) MarkRead(ctx context.Context, conversationID, userID int64, lastReadMessageID *int64) (int64, *int64, error) {
	db := s.gorm.WithContext(ctx)

	pos := int64(0)
	if lastReadMessageID != nil && *lastReadMessageID > 0 {
		pos = *lastReadMessageID
	} else {
		// 旧语义「标记全部已读」：读到该会话最新一条（含自己发的，取最大 id 即可）
		var maxID *int64
		if err := db.Table("messages").
			Select("MAX(id)").
			Where("conversation_id = ? AND deleted_at IS NULL", conversationID).
			Scan(&maxID).Error; err != nil {
			return 0, nil, err
		}
		if maxID != nil && *maxID > 0 {
			pos = *maxID
		}
	}

	if pos > 0 {
		// GREATEST + COALESCE：位置只前进；MySQL 里 GREATEST(NULL, x) 会返回 NULL，必须先兜底
		if err := db.Table("conversation_members").
			Where("conversation_id = ? AND user_id = ?", conversationID, userID).
			Update("last_read_message_id", gorm.Expr("GREATEST(COALESCE(last_read_message_id, 0), ?)", pos)).Error; err != nil {
			return 0, nil, err
		}
		// 读回实际位置：并发的更靠前的上报可能已经把位置推得更远，广播要用真实值
		var cur struct {
			LastReadMessageID *int64 `gorm:"column:last_read_message_id"`
		}
		if err := db.Table("conversation_members").
			Select("last_read_message_id").
			Where("conversation_id = ? AND user_id = ?", conversationID, userID).
			Take(&cur).Error; err == nil && cur.LastReadMessageID != nil {
			pos = *cur.LastReadMessageID
		}
	}

	var unread int64
	q := db.Table("messages").
		Where("conversation_id = ? AND from_id <> ? AND deleted_at IS NULL", conversationID, userID)
	if pos > 0 {
		q = q.Where("id > ?", pos)
	}
	if err := q.Count(&unread).Error; err != nil {
		return 0, nil, err
	}
	if err := db.Table("conversation_members").
		Where("conversation_id = ? AND user_id = ?", conversationID, userID).
		Update("unread", unread).Error; err != nil {
		return 0, nil, err
	}

	var readPos *int64
	if pos > 0 {
		v := pos
		readPos = &v
	}
	return unread, readPos, nil
}

// GetReadReceipts 会话内各成员已读位置。
func (s *MySqlStore) GetReadReceipts(ctx context.Context, conversationID int64) ([]types.ReadReceipt, error) {
	out := []types.ReadReceipt{}
	err := s.gorm.WithContext(ctx).Table("conversation_members").
		Where("conversation_id = ?", conversationID).
		Find(&out).Error
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ==================== 文件 ====================

// SaveFile 落库文件记录。
func (s *MySqlStore) SaveFile(ctx context.Context, in SaveFileInput) (*types.FileRecord, error) {
	storage := in.Storage
	if storage == "" {
		storage = "local"
	}
	var created time.Time
	if err := s.gorm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := map[string]any{
			"uuid": in.UUID, "filename": in.Filename, "mime": in.Mime, "size": in.Size,
			"storage": storage, "url": in.URL, "hash": in.Hash, "using_file_id": in.UsingFileID, "created_at": time.Now().UTC(),
		}
		if err := tx.Table("files").Create(row).Error; err != nil {
			return err
		}
		// 回读落库后的 created_at（DATETIME(3) 会截断纳秒），与旧实现的返回值一致。
		var back struct {
			CreatedAt time.Time `gorm:"column:created_at"`
		}
		if err := tx.Table("files").Select("created_at").Where("uuid = ?", in.UUID).Take(&back).Error; err != nil {
			return err
		}
		created = back.CreatedAt
		return nil
	}); err != nil {
		return nil, err
	}
	return &types.FileRecord{
		UUID: in.UUID, Filename: in.Filename, Mime: in.Mime, Size: in.Size,
		Storage: storage, URL: in.URL, Hash: in.Hash, UsingFileID: in.UsingFileID, CreatedAt: toIso(created),
	}, nil
}

// GetFileByUUID 按 UUID 取文件。
func (s *MySqlStore) GetFileByUUID(ctx context.Context, uuid string) (*types.FileRecord, error) {
	var r types.FileRow
	err := s.gorm.WithContext(ctx).Table("files").Where("uuid = ?", uuid).Take(&r).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &types.FileRecord{UUID: r.UUID, Filename: r.Filename, Mime: r.Mime, Size: r.Size, Storage: r.Storage, URL: r.URL, Hash: r.Hash, UsingFileID: r.UsingFileID, CreatedAt: toIso(r.CreatedAt)}, nil
}

// GetFileByURL 按存储的相对 URL 取文件记录（实体或引用）。
func (s *MySqlStore) GetFileByURL(ctx context.Context, fileURL string) (*types.FileRecord, error) {
	var r types.FileRow
	err := s.gorm.WithContext(ctx).Table("files").Where("url = ?", fileURL).Take(&r).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &types.FileRecord{UUID: r.UUID, Filename: r.Filename, Mime: r.Mime, Size: r.Size, Storage: r.Storage, URL: r.URL, Hash: r.Hash, UsingFileID: r.UsingFileID, CreatedAt: toIso(r.CreatedAt)}, nil
}

// FindFileByHash 按 SHA256 hash 查找已存在的实体文件记录（仅匹配 using_file_id 为空的实体，不含引用记录）。
func (s *MySqlStore) FindFileByHash(ctx context.Context, hash string) (*types.FileRecord, error) {
	var r types.FileRow
	err := s.gorm.WithContext(ctx).Table("files").
		Where("hash = ?", hash).
		Where("using_file_id IS NULL OR using_file_id = ''").
		Take(&r).Error
	if gormNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &types.FileRecord{UUID: r.UUID, Filename: r.Filename, Mime: r.Mime, Size: r.Size, Storage: r.Storage, URL: r.URL, Hash: r.Hash, UsingFileID: r.UsingFileID, CreatedAt: toIso(r.CreatedAt)}, nil
}

// FilenameExists 判断是否已有记录使用该文件名（实体或引用均计入，用于同名加 _N 后缀）。
func (s *MySqlStore) FilenameExists(ctx context.Context, filename string) (bool, error) {
	var cnt int64
	err := s.gorm.WithContext(ctx).Table("files").Where("filename = ?", filename).Count(&cnt).Error
	if err != nil {
		return false, err
	}
	return cnt > 0, nil
}

// ==================== 好友 ====================

// AddFriend 加好友（无序对）。
func (s *MySqlStore) AddFriend(ctx context.Context, a, b int64) error {
	x, y := a, b
	if x > y {
		x, y = y, x
	}
	err := s.gorm.WithContext(ctx).Table("friends").
		Create(map[string]any{"user_a": x, "user_b": y, "created_at": time.Now().UTC()}).Error
	if err != nil {
		if isUniqueErr(err) {
			return &AlreadyExistsError{Msg: "already friends"}
		}
		return err
	}
	return nil
}

// RemoveFriend 删好友。
func (s *MySqlStore) RemoveFriend(ctx context.Context, a, b int64) error {
	x, y := a, b
	if x > y {
		x, y = y, x
	}
	res := s.gorm.WithContext(ctx).Table("friends").
		Where("user_a = ? AND user_b = ?", x, y).
		Delete(nil)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return &NotFoundError{Msg: "not friends"}
	}
	return nil
}

// friendPairRow ListFriends 的临时行。
type friendPairRow struct {
	UserA     int64     `gorm:"column:user_a"`
	UserB     int64     `gorm:"column:user_b"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

// ListFriends 列好友（联对方用户）。
func (s *MySqlStore) ListFriends(ctx context.Context, userID int64) ([]types.Friend, error) {
	rows := []friendPairRow{}
	if err := s.gorm.WithContext(ctx).Table("friends f").
		Select("f.user_a, f.user_b, f.created_at").
		Where("f.user_a = ? OR f.user_b = ?", userID, userID).
		Order("f.created_at ASC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := []types.Friend{}
	for _, p := range rows {
		other := p.UserA
		if other == userID {
			other = p.UserB
		}
		u, err := s.GetUserByID(ctx, other)
		if err != nil {
			return nil, err
		}
		if u == nil {
			continue
		}
		nick := u.Nick
		if nick == "" {
			nick = u.Username
		}
		out = append(out, types.Friend{UserID: u.ID, Username: u.Username, Nick: nick, Avatar: u.Avatar, AddedAt: toIso(p.CreatedAt)})
	}
	return out, nil
}

// ==================== 好友申请 ====================

// CreateFriendRequest 创建好友申请（from→to，去重：已有 pending 则复用）。
func (s *MySqlStore) CreateFriendRequest(ctx context.Context, fromID, toID int64) (*types.FriendRequestRow, error) {
	// 已有 pending 申请则直接返回
	var existing types.FriendRequestRow
	if err := s.gorm.WithContext(ctx).
		Where("from_id = ? AND to_id = ? AND status = ?", fromID, toID, "pending").
		First(&existing).Error; err == nil {
		return &existing, nil
	}
	now := time.Now().UTC()
	row := types.FriendRequestRow{FromID: fromID, ToID: toID, Status: "pending", CreatedAt: now, UpdatedAt: now}
	if err := s.gorm.WithContext(ctx).Create(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// ListPendingFriendRequests 列出收到的待处理好友申请（联申请人信息）。
func (s *MySqlStore) ListPendingFriendRequests(ctx context.Context, toUserID int64) ([]types.FriendRequest, error) {
	var rows []types.FriendRequestRow
	if err := s.gorm.WithContext(ctx).
		Where("to_id = ? AND status = ?", toUserID, "pending").
		Order("created_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := []types.FriendRequest{}
	for _, r := range rows {
		u, err := s.GetUserByID(ctx, r.FromID)
		if err != nil || u == nil {
			continue
		}
		nick := u.Nick
		if nick == "" {
			nick = u.Username
		}
		out = append(out, types.FriendRequest{
			ID: r.ID, FromID: r.FromID, FromName: u.Username,
			FromNick: nick, FromAvatar: u.Avatar,
			Status: r.Status, CreatedAt: toIso(r.CreatedAt),
		})
	}
	return out, nil
}

// RespondFriendRequest 处理好友申请（accept/reject），accept 时自动互加好友。
func (s *MySqlStore) RespondFriendRequest(ctx context.Context, requestID, responderID int64, accept bool) error {
	var row types.FriendRequestRow
	if err := s.gorm.WithContext(ctx).First(&row, requestID).Error; err != nil {
		return &NotFoundError{Msg: "request not found"}
	}
	if row.ToID != responderID {
		return &NotFoundError{Msg: "not your request"}
	}
	if row.Status != "pending" {
		return &AlreadyExistsError{Msg: "already processed"}
	}
	status := "rejected"
	if accept {
		status = "accepted"
	}
	if err := s.gorm.WithContext(ctx).Model(&row).
		Updates(map[string]any{"status": status, "updated_at": time.Now().UTC()}).Error; err != nil {
		return err
	}
	if accept {
		if err := s.AddFriend(ctx, row.FromID, row.ToID); err != nil {
			var ae *AlreadyExistsError
			if !errors.As(err, &ae) {
				return err
			}
		}
	}
	return nil
}

// HasPendingRequest 检查 from→to 是否有 pending 申请。
func (s *MySqlStore) HasPendingRequest(ctx context.Context, fromID, toID int64) (bool, error) {
	var count int64
	if err := s.gorm.WithContext(ctx).Model(&types.FriendRequestRow{}).
		Where("from_id = ? AND to_id = ? AND status = ?", fromID, toID, "pending").
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}
