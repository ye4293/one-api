package model

import (
	"strings"

	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/common/helper"
	"github.com/songquanpeng/one-api/common/logger"
	"gorm.io/gorm"
)

// UserAuditLog 用户行为审计日志
type UserAuditLog struct {
	Id           int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	CreatedAt    int64  `json:"created_at" gorm:"index:idx_ual_created_at"`
	UserId       int    `json:"user_id" gorm:"index:idx_ual_user_created,priority:1"`
	Username     string `json:"username" gorm:"type:varchar(100);index"`
	ActorRole    int    `json:"actor_role" gorm:"default:0"`
	Action       string `json:"action" gorm:"type:varchar(100);index:idx_ual_action_created,priority:1"`
	ResourceType string `json:"resource_type" gorm:"type:varchar(50);index:idx_ual_resource,priority:1"`
	ResourceId   string `json:"resource_id" gorm:"type:varchar(100);index:idx_ual_resource,priority:2"`
	Method       string `json:"method" gorm:"type:varchar(10)"`
	Path         string `json:"path" gorm:"type:varchar(255)"`
	StatusCode   int    `json:"status_code" gorm:"default:0"`
	Success      bool   `json:"success" gorm:"default:false;index"`
	ClientIP     string `json:"client_ip" gorm:"type:varchar(64)"`
	UserAgent    string `json:"user_agent" gorm:"type:varchar(255)"`
	RequestId    string `json:"request_id" gorm:"type:varchar(100);index"`
	Detail       string `json:"detail" gorm:"type:text"`
	ErrorMsg     string `json:"error_msg" gorm:"type:varchar(500)"`
}

func (UserAuditLog) TableName() string {
	return "user_audit_logs"
}

// RecordUserAudit 写入一条行为审计日志，失败不影响主流程
func RecordUserAudit(log *UserAuditLog) {
	if log == nil {
		return
	}
	log.Detail = auditlog.RedactMFA(log.Detail)
	log.ErrorMsg = auditlog.RedactMFA(log.ErrorMsg)
	if log.CreatedAt == 0 {
		log.CreatedAt = helper.GetTimestamp()
	}
	if log.UserAgent != "" && len(log.UserAgent) > 255 {
		log.UserAgent = log.UserAgent[:255]
	}
	if log.ClientIP != "" && len(log.ClientIP) > 64 {
		log.ClientIP = log.ClientIP[:64]
	}
	if len(log.Action) > 100 {
		log.Action = log.Action[:100]
	}
	if len(log.Path) > 255 {
		log.Path = log.Path[:255]
	}
	if len(log.Username) > 100 {
		log.Username = log.Username[:100]
	}
	if len(log.ErrorMsg) > 500 {
		log.ErrorMsg = log.ErrorMsg[:500]
	}
	if len(log.ResourceId) > 100 {
		log.ResourceId = log.ResourceId[:100]
	}
	db := DB
	if db == nil {
		return
	}
	if err := db.Create(log).Error; err != nil {
		logger.SysError("failed to record user audit log: " + err.Error())
	}
}

// AuditLogFilter 查询过滤条件
type AuditLogFilter struct {
	UserId       int
	Username     string
	Action       string
	ResourceType string
	ResourceId   string
	Success      *bool
	StartTime    int64
	EndTime      int64
	Keyword      string
	Page         int
	PageSize     int
}

func buildAuditQuery(f AuditLogFilter) *gorm.DB {
	db := DB.Model(&UserAuditLog{})
	if f.UserId > 0 {
		db = db.Where("user_id = ?", f.UserId)
	}
	if f.Username != "" {
		db = db.Where("username = ?", f.Username)
	}
	if f.Action != "" {
		db = db.Where("action = ?", f.Action)
	}
	if f.ResourceType != "" {
		db = db.Where("resource_type = ?", f.ResourceType)
	}
	if f.ResourceId != "" {
		db = db.Where("resource_id = ?", f.ResourceId)
	}
	if f.Success != nil {
		db = db.Where("success = ?", *f.Success)
	}
	if f.StartTime > 0 {
		db = db.Where("created_at >= ?", f.StartTime)
	}
	if f.EndTime > 0 {
		db = db.Where("created_at <= ?", f.EndTime)
	}
	if f.Keyword != "" {
		like := "%" + strings.TrimSpace(f.Keyword) + "%"
		db = db.Where("(username LIKE ? OR action LIKE ? OR path LIKE ? OR resource_id LIKE ? OR detail LIKE ?)", like, like, like, like, like)
	}
	return db
}

// GetUserAuditLogs 分页查询
func GetUserAuditLogs(f AuditLogFilter) ([]UserAuditLog, int64, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize <= 0 || f.PageSize > 200 {
		f.PageSize = 20
	}
	var total int64
	q := buildAuditQuery(f)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var logs []UserAuditLog
	err := q.Order("id DESC").Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).Find(&logs).Error
	for i := range logs {
		logs[i].Detail = auditlog.RedactMFA(logs[i].Detail)
		logs[i].ErrorMsg = auditlog.RedactMFA(logs[i].ErrorMsg)
	}
	return logs, total, err
}

// GetUserAuditLogById 查询单条详情
func GetUserAuditLogById(id int64) (*UserAuditLog, error) {
	var log UserAuditLog
	if err := DB.First(&log, id).Error; err != nil {
		return nil, err
	}
	log.Detail = auditlog.RedactMFA(log.Detail)
	log.ErrorMsg = auditlog.RedactMFA(log.ErrorMsg)
	return &log, nil
}
