package controller

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/model"
)

// parseAuditLogFilter 解析查询参数
func parseAuditLogFilter(c *gin.Context) model.AuditLogFilter {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("pagesize", "20"))
	f := model.AuditLogFilter{
		Username:     c.Query("username"),
		Action:       c.Query("action"),
		ResourceType: c.Query("resource_type"),
		ResourceId:   c.Query("resource_id"),
		Keyword:      c.Query("keyword"),
		Page:         page,
		PageSize:     pageSize,
	}
	if v := c.Query("user_id"); v != "" {
		f.UserId, _ = strconv.Atoi(v)
	}
	if v := c.Query("success"); v != "" {
		b := v == "true" || v == "1"
		f.Success = &b
	}
	if v := c.Query("start_time"); v != "" {
		f.StartTime, _ = strconv.ParseInt(v, 10, 64)
	}
	if v := c.Query("end_time"); v != "" {
		f.EndTime, _ = strconv.ParseInt(v, 10, 64)
	}
	return f
}

// GetUserAuditLogs 管理员查询行为审计日志
func GetUserAuditLogs(c *gin.Context) {
	f := parseAuditLogFilter(c)
	logs, total, err := model.GetUserAuditLogs(f)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"list":        logs,
			"currentPage": f.Page,
			"pageSize":    f.PageSize,
			"total":       total,
		},
	})
}

// GetSelfAuditLogs 普通用户查询自己的行为审计日志
func GetSelfAuditLogs(c *gin.Context) {
	f := parseAuditLogFilter(c)
	f.UserId = c.GetInt("id") // 强制只看自己
	f.Username = ""
	logs, total, err := model.GetUserAuditLogs(f)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"list":        logs,
			"currentPage": f.Page,
			"pageSize":    f.PageSize,
			"total":       total,
		},
	})
}

// GetUserAuditLogDetail 查询单条审计详情
func GetUserAuditLogDetail(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "无效的 id"})
		return
	}
	log, err := model.GetUserAuditLogById(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}
	if c.GetInt("role") < 100 && log.UserId != c.GetInt("id") {
		c.JSON(http.StatusForbidden, gin.H{"success": false, "message": "无权限查看该日志"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": log})
}
