package db

import (
	"context"
	"time"

	"gorm.io/gorm"

	"mochi-oa-server-go/internal/types"
)

// 本文件实现「公司级审批人名单」配置的 MySQL 访问（表 company_approval_approver）。
// 语义：名单内成员在本公司所有审批（考勤/报销/垫付/上网申请）中均具备审批资格；
// 公司 owner/admin 与全局 server admin 恒可审批，不依赖本名单。仅公司 owner/admin 可增删改。

// GetApproverList 取某公司的审批人 userId 列表（按 id 升序）。
func (s *MySqlStore) GetApproverList(ctx context.Context, companyID int64) ([]int64, error) {
	var rows []types.CompanyApprovalApproverRow
	if err := s.gorm.WithContext(ctx).Table("company_approval_approver").
		Where("company_id = ?", companyID).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.UserID)
	}
	return ids, nil
}

// IsApprover 判断某用户是否在该公司审批人名单内（名单判定的单点入口）。
func (s *MySqlStore) IsApprover(ctx context.Context, companyID, userID int64) (bool, error) {
	var count int64
	if err := s.gorm.WithContext(ctx).Table("company_approval_approver").
		Where("company_id = ? AND user_id = ?", companyID, userID).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// SetApproverList 整表替换某公司的审批人名单（删旧插新，事务内完成）。
// userIDs 为空 = 清空该公司审批人名单；createdBy 记录执行配置的用户 id。
func (s *MySqlStore) SetApproverList(ctx context.Context, companyID int64, userIDs []int64, createdBy int64) error {
	now := time.Now().UTC()
	return s.gorm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("company_approval_approver").Where("company_id = ?", companyID).Delete(&types.CompanyApprovalApproverRow{}).Error; err != nil {
			return err
		}
		for _, uid := range userIDs {
			row := types.CompanyApprovalApproverRow{
				CompanyID: companyID,
				UserID:    uid,
				CreatedBy: createdBy,
				CreatedAt: now,
				UpdatedAt: now,
			}
			if err := tx.Table("company_approval_approver").Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
