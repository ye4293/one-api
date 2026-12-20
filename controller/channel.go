package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/auditlog"
	"github.com/songquanpeng/one-api/common/helper"
	"github.com/songquanpeng/one-api/common/logger"
	"github.com/songquanpeng/one-api/model"
)

// validateChannelBaseURL 校验渠道上游地址，阻止指向内网、回环、云元数据（169.254.169.254）等地址的 SSRF。
func validateChannelBaseURL(baseURL string) error {
	return helper.ValidateOutboundURL(baseURL)
}

func GetAllChannels(c *gin.Context) {
	page, _ := strconv.Atoi(c.Query("page"))
	if page < 0 {
		page = 0
	}
	pagesize, _ := strconv.Atoi(c.Query("pagesize"))
	currentPage := page

	channels, total, err := model.GetChannelsAndCount(page, pagesize)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"list":        channels,
			"currentPage": currentPage,
			"pageSize":    pagesize,
			"total":       total,
		},
	})
}

func SearchChannels(c *gin.Context) {
	keyword := c.Query("keyword")
	pageStr := c.Query("page")
	pageSizeStr := c.Query("pagesize")
	statusStr := c.Query("status") // 获取status参数
	typeStr := c.Query("type")     // 获取type参数

	page, err := strconv.Atoi(pageStr)
	if err != nil || page < 1 {
		page = 1
	}

	pagesize, err := strconv.Atoi(pageSizeStr)
	if err != nil || pagesize <= 0 {
		pagesize = 10
	}

	var status *int
	if statusStr != "" {
		statusInt, err := strconv.Atoi(statusStr)
		if err == nil && (statusInt == 1 || statusInt == 2 || statusInt == 3) {
			status = &statusInt
		}
	}

	var channelType *int
	if typeStr != "" {
		typeInt, err := strconv.Atoi(typeStr)
		if err == nil {
			channelType = &typeInt
		}
	}

	currentPage := page
	channels, total, typeCounts, err := model.SearchChannelsAndCount(keyword, status, channelType, page, pagesize)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"list":        channels,
			"currentPage": currentPage,
			"pageSize":    pagesize,
			"total":       total,
			"type_counts": typeCounts,
		},
	})
}

func GetChannel(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	channel, err := model.GetChannelById(id, false)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    channel,
	})
}

func AddChannel(c *gin.Context) {
	// 创建临时结构来接收前端数据，包括多密钥配置
	var requestData struct {
		model.Channel
		KeySelectionMode int `json:"key_selection_mode"`
		BatchImportMode  int `json:"batch_import_mode"`
	}

	err := c.ShouldBindJSON(&requestData)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	channel := requestData.Channel

	channel.CreatedTime = helper.GetTimestamp()

	// 验证 HeaderOverride 字段的 JSON 格式
	if channel.HeaderOverride != nil && *channel.HeaderOverride != "" {
		trimmed := strings.TrimSpace(*channel.HeaderOverride)
		if trimmed != "" && !json.Valid([]byte(trimmed)) {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "自定义请求头覆盖必须是合法的 JSON 格式",
			})
			return
		}
		channel.HeaderOverride = &trimmed
	}
	if channel.BaseURL != nil {
		if err := validateChannelBaseURL(*channel.BaseURL); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "渠道上游地址不合法: " + err.Error(),
			})
			return
		}
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("AddChannel: Received request for channel type %d", channel.Type))
	logger.Info(c.Request.Context(), fmt.Sprintf("AddChannel: Comparing with VertexAI type %d. Is VertexAI? %v", common.ChannelTypeVertexAI, channel.Type == common.ChannelTypeVertexAI))

	// 检查是否为多Key聚合模式
	var keys []string
	if channel.Type == common.ChannelTypeVertexAI {
		keys = common.ExtractJSONObjects(channel.Key)
		logger.Info(c.Request.Context(), fmt.Sprintf("AddChannel: Parsed %d JSON objects for VertexAI", len(keys)))
	} else {
		keys = strings.Split(channel.Key, "\n")
		logger.Info(c.Request.Context(), fmt.Sprintf("AddChannel: Split keys by newline, found %d parts for channel type %d", len(keys), channel.Type))
	}

	validKeys := []string{}
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key != "" {
			validKeys = append(validKeys, key)
		}
	}

	if len(validKeys) > 1 {
		// 多Key聚合模式：创建一个聚合渠道
		channel.Key = strings.Join(validKeys, "\n")
		channel.MultiKeyInfo.IsMultiKey = true
		channel.MultiKeyInfo.KeyCount = len(validKeys)
		// 使用前端配置，有默认值兜底
		keySelectionMode := model.KeySelectionMode(requestData.KeySelectionMode)
		if keySelectionMode != 0 && keySelectionMode != 1 {
			keySelectionMode = 1 // 默认随机模式
		}
		batchImportMode := model.BatchImportMode(requestData.BatchImportMode)
		if batchImportMode != 0 && batchImportMode != 1 {
			batchImportMode = 1 // 默认追加模式
		}

		channel.MultiKeyInfo.KeySelectionMode = keySelectionMode
		channel.MultiKeyInfo.PollingIndex = 0
		channel.MultiKeyInfo.KeyStatusList = make(map[int]int)
		channel.MultiKeyInfo.KeyMetadata = make(map[int]model.KeyMetadata)
		channel.MultiKeyInfo.LastBatchImportTime = helper.GetTimestamp()
		channel.MultiKeyInfo.BatchImportMode = batchImportMode

		// 初始化每个Key的元数据和状态
		batchId := fmt.Sprintf("batch_%d", time.Now().Unix())
		for i := range validKeys {
			// 设置Key状态为启用
			channel.MultiKeyInfo.KeyStatusList[i] = common.ChannelStatusEnabled
			// 设置Key元数据
			channel.MultiKeyInfo.KeyMetadata[i] = model.KeyMetadata{
				Balance:     0,
				Usage:       0,
				LastUsed:    0,
				ImportBatch: batchId,
				Note:        "",
			}
		}

		err = channel.Insert()
	} else {
		// 单Key模式：使用原有逻辑
		if len(validKeys) > 0 {
			channel.Key = validKeys[0]
		}
		err = channel.Insert()
	}
	if err != nil {
		auditlog.SetAction(c, "channel.create")
		auditlog.SetResource(c, "channel", strconv.Itoa(channel.Id))
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	auditlog.SetAction(c, "channel.create")
	auditlog.SetResource(c, "channel", strconv.Itoa(channel.Id))
	auditlog.SetDetail(c, map[string]any{
		"name":         channel.Name,
		"type":         channel.Type,
		"status":       channel.Status,
		"model":        channel.Models,
		"is_multi_key": channel.MultiKeyInfo.IsMultiKey,
		"key_count":    channel.MultiKeyInfo.KeyCount,
	})
	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"message":    "",
		"channel_id": channel.Id,
	})
}

func DeleteChannel(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	channel := model.Channel{Id: id}
	auditlog.SetAction(c, "channel.delete")
	auditlog.SetResource(c, "channel", strconv.Itoa(id))
	// 删除前取名称便于审计追溯
	if existing, getErr := model.GetChannelById(id, true); getErr == nil && existing != nil {
		auditlog.SetDetail(c, map[string]any{"name": existing.Name, "type": existing.Type})
	}
	err := channel.Delete()
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

func BatchDelteChannel(c *gin.Context) {
	var request struct {
		Ids []int `json:"ids"`
	}

	if err := c.BindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request body",
		})
		return
	}
	if len(request.Ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "No IDs provided for deletion",
		})
		return
	}
	auditlog.SetAction(c, "channel.batch_delete")
	auditlog.SetResource(c, "channel", "")
	auditlog.SetDetail(c, map[string]any{"ids": request.Ids})
	err := model.BatchDeleteChannel(request.Ids)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	// 返回成功响应
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Channels deleted successfully",
	})
}

// BatchDisableChannel 批量禁用渠道
func BatchDisableChannel(c *gin.Context) {
	var request struct {
		Ids []int `json:"ids"`
	}

	if err := c.BindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request body",
		})
		return
	}
	if len(request.Ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "No IDs provided for disable",
		})
		return
	}
	auditlog.SetAction(c, "channel.batch_disable")
	auditlog.SetResource(c, "channel", "")
	auditlog.SetDetail(c, map[string]any{"ids": request.Ids})

	err := model.BatchUpdateChannelStatus(request.Ids, common.ChannelStatusManuallyDisabled)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Successfully disabled %d channels", len(request.Ids)),
	})
}

// BatchEnableChannel 批量启用渠道
func BatchEnableChannel(c *gin.Context) {
	var request struct {
		Ids []int `json:"ids"`
	}

	if err := c.BindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "Invalid request body",
		})
		return
	}
	if len(request.Ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"message": "No IDs provided for enable",
		})
		return
	}
	auditlog.SetAction(c, "channel.batch_enable")
	auditlog.SetResource(c, "channel", "")
	auditlog.SetDetail(c, map[string]any{"ids": request.Ids})

	err := model.BatchUpdateChannelStatus(request.Ids, common.ChannelStatusEnabled)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Successfully enabled %d channels", len(request.Ids)),
	})
}

func DeleteDisabledChannel(c *gin.Context) {
	auditlog.SetAction(c, "channel.delete_disabled")
	auditlog.SetResource(c, "channel", "")
	rows, err := model.DeleteDisabledChannel()
	if err == nil {
		auditlog.SetDetail(c, map[string]any{"deleted_rows": rows})
	}
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    rows,
	})
}

// 工具函数：智能更新渠道字段
func updateChannelFields(target *model.Channel, source *model.Channel, rawBody map[string]interface{}) {
	// 字符串字段
	if source.Name != "" {
		target.Name = source.Name
	}

	// 数值字段
	if source.Type != 0 {
		target.Type = source.Type
	}
	if source.Status != 0 {
		target.Status = source.Status
	}

	// 允许空值的字符串字段
	stringFields := []struct {
		sourceVal *string
		targetVal **string
		jsonKey   string
	}{
		{source.BaseURL, &target.BaseURL, "base_url"},
		{source.ModelMapping, &target.ModelMapping, "model_mapping"},
		{source.HeaderOverride, &target.HeaderOverride, "header_override"},
	}

	for _, field := range stringFields {
		if field.sourceVal != nil {
			*field.targetVal = field.sourceVal
		}
	}

	// 密钥不再回显，编辑时省略或留空均保留已有密钥。
	if _, exists := rawBody["key"]; exists && strings.TrimSpace(source.Key) != "" {
		target.Key = source.Key
	}
	// 直接赋值的字段（允许空值）
	if _, exists := rawBody["group"]; exists {
		target.Group = source.Group
	}
	if _, exists := rawBody["models"]; exists {
		target.Models = source.Models
	}
	if _, exists := rawBody["other"]; exists {
		target.Other = source.Other
	}
	if _, exists := rawBody["config"]; exists {
		target.Config = source.Config
	}

	// 指针数值字段
	if source.Priority != nil {
		target.Priority = source.Priority
	}
	if source.Weight != nil {
		target.Weight = source.Weight
	}
	if _, exists := rawBody["discount"]; exists {
		target.Discount = source.Discount
	}
	// 收购单价：允许设 0（未配置），用 rawBody 存在性判断而非零值，否则无法清空
	if _, exists := rawBody["unit_price"]; exists {
		target.UnitPrice = source.UnitPrice
	}

	// 特殊处理布尔字段
	if autoDisabledValue, exists := rawBody["auto_disabled"]; exists {
		if autoBool, ok := autoDisabledValue.(bool); ok {
			target.AutoDisabled = autoBool
		}
	}
	if autoEnabledValue, exists := rawBody["auto_enabled"]; exists {
		if autoBool, ok := autoEnabledValue.(bool); ok {
			target.AutoEnabled = autoBool
		}
	}

	// 测试模型：允许空字符串以支持清空
	if testModelValue, exists := rawBody["test_model"]; exists {
		if testModelStr, ok := testModelValue.(string); ok {
			target.TestModel = testModelStr
		}
	}

	// 渠道扩展设置（上游模型巡检等配置）
	if _, exists := rawBody["other_settings"]; exists {
		target.OtherSettings = source.OtherSettings
	}
}

// 工具函数：处理多密钥渠道更新
func updateMultiKeyChannel(ctx context.Context, channel *model.Channel, existingChannel *model.Channel, requestData *struct {
	model.Channel
	KeySelectionMode int `json:"key_selection_mode"`
	BatchImportMode  int `json:"batch_import_mode"`
}) {
	// 验证并设置模式
	keySelectionMode := model.KeySelectionMode(requestData.KeySelectionMode)
	if keySelectionMode != 0 && keySelectionMode != 1 {
		keySelectionMode = channel.MultiKeyInfo.KeySelectionMode
	}

	batchImportMode := model.BatchImportMode(requestData.BatchImportMode)
	if batchImportMode != 0 && batchImportMode != 1 {
		batchImportMode = channel.MultiKeyInfo.BatchImportMode
	}

	// 更新配置
	channel.MultiKeyInfo.KeySelectionMode = keySelectionMode
	channel.MultiKeyInfo.BatchImportMode = batchImportMode

	// 处理密钥更新
	newKeyData := strings.TrimSpace(requestData.Channel.Key)
	if newKeyData == "" {
		return
	}

	logger.Info(ctx, fmt.Sprintf("Updating keys for multi-key channel %d with mode %d", channel.Id, batchImportMode))

	// 解析新密钥
	validNewKeys := parseKeys(newKeyData, channel.Type)
	if len(validNewKeys) == 0 {
		return
	}

	// 根据模式合并密钥
	var finalKeys []string
	if batchImportMode == 0 { // 覆盖模式
		finalKeys = validNewKeys
		logger.Info(ctx, fmt.Sprintf("Channel %d: Overwriting with %d new keys", channel.Id, len(validNewKeys)))
	} else { // 追加模式
		existingKeys := existingChannel.ParseKeys()
		finalKeys = append(existingKeys, validNewKeys...)
		logger.Info(ctx, fmt.Sprintf("Channel %d: Appending %d keys to existing %d keys", channel.Id, len(validNewKeys), len(existingKeys)))
	}

	// 更新密钥信息
	channel.Key = strings.Join(finalKeys, "\n")
	channel.MultiKeyInfo.KeyCount = len(finalKeys)

	// 初始化或更新密钥状态
	initializeKeyStatus(channel, existingChannel, validNewKeys, batchImportMode)

	channel.MultiKeyInfo.LastBatchImportTime = helper.GetTimestamp()
}

// 工具函数：解析密钥
func parseKeys(keyData string, channelType int) []string {
	var newKeys []string
	if channelType == common.ChannelTypeVertexAI {
		newKeys = common.ExtractJSONObjects(keyData)
	} else {
		newKeys = strings.Split(keyData, "\n")
	}

	validKeys := make([]string, 0, len(newKeys))
	for _, key := range newKeys {
		if trimmed := strings.TrimSpace(key); trimmed != "" {
			validKeys = append(validKeys, trimmed)
		}
	}
	return validKeys
}

// 工具函数：初始化密钥状态
func initializeKeyStatus(channel *model.Channel, existingChannel *model.Channel, newKeys []string, batchImportMode model.BatchImportMode) {
	// 确保map已初始化
	if channel.MultiKeyInfo.KeyStatusList == nil {
		channel.MultiKeyInfo.KeyStatusList = make(map[int]int)
	}
	if channel.MultiKeyInfo.KeyMetadata == nil {
		channel.MultiKeyInfo.KeyMetadata = make(map[int]model.KeyMetadata)
	}

	batchId := fmt.Sprintf("batch_%d", time.Now().Unix())

	if batchImportMode == 0 { // 覆盖模式
		channel.MultiKeyInfo.KeyStatusList = make(map[int]int)
		channel.MultiKeyInfo.KeyMetadata = make(map[int]model.KeyMetadata)

		for i := range newKeys {
			channel.MultiKeyInfo.KeyStatusList[i] = common.ChannelStatusEnabled
			channel.MultiKeyInfo.KeyMetadata[i] = model.KeyMetadata{
				Balance: 0, Usage: 0, LastUsed: 0, ImportBatch: batchId, Note: "",
			}
		}
	} else { // 追加模式
		startIndex := len(existingChannel.ParseKeys())
		for i := range newKeys {
			keyIndex := startIndex + i
			channel.MultiKeyInfo.KeyStatusList[keyIndex] = common.ChannelStatusEnabled
			channel.MultiKeyInfo.KeyMetadata[keyIndex] = model.KeyMetadata{
				Balance: 0, Usage: 0, LastUsed: 0, ImportBatch: batchId, Note: "",
			}
		}
	}
}

func UpdateChannel(c *gin.Context) {
	// 创建临时结构来接收前端数据，包括多密钥配置
	var requestData struct {
		model.Channel
		KeySelectionMode int `json:"key_selection_mode"`
		BatchImportMode  int `json:"batch_import_mode"`
	}

	// 获取原始请求体用于字段检查
	rawBodyBytes, _ := c.GetRawData()
	rawBody := make(map[string]interface{})
	if len(rawBodyBytes) > 0 {
		json.Unmarshal(rawBodyBytes, &rawBody)
	}

	// 重新绑定JSON数据
	if err := json.Unmarshal(rawBodyBytes, &requestData); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	// 获取现有渠道信息
	existingChannel, err := model.GetChannelById(requestData.Channel.Id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "获取现有渠道信息失败: " + err.Error(),
		})
		return
	}

	// 基于现有渠道信息创建更新对象
	channel := *existingChannel

	// 智能更新字段
	updateChannelFields(&channel, &requestData.Channel, rawBody)

	// 验证 HeaderOverride 字段的 JSON 格式
	if channel.HeaderOverride != nil && *channel.HeaderOverride != "" {
		trimmed := strings.TrimSpace(*channel.HeaderOverride)
		if trimmed != "" && !json.Valid([]byte(trimmed)) {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "自定义请求头覆盖必须是合法的 JSON 格式",
			})
			return
		}
		channel.HeaderOverride = &trimmed
	}
	if channel.BaseURL != nil {
		if err := validateChannelBaseURL(*channel.BaseURL); err != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "渠道上游地址不合法: " + err.Error(),
			})
			return
		}
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("UpdateChannel: channel.Id=%d, IsMultiKey=%v", channel.Id, channel.MultiKeyInfo.IsMultiKey))
	logger.Info(c.Request.Context(), fmt.Sprintf("UpdateChannel: Received batch_import_mode=%d from frontend", requestData.BatchImportMode))

	// 防止 lost-update：existingChannel 是打开编辑页时读的快照，管理员在页面停留期间
	// AutoDisableChannelById / 恢复探针可能已经改过 auto_disable_count / auto_enabled / auto_disabled_*
	// 等内部管理字段。channel.Update() 内部通过 Updates(struct) 与 Select("auto_enabled").Updates(map)
	// 强制写这些字段，若不重读会把陈旧值覆盖回去，静默回滚熔断锁死。
	// 参见 docs/plans/2026-08-26-auto-disable-circuit-breaker.md
	{
		var fresh model.Channel
		if reloadErr := model.DB.Select(
			"auto_disable_count", "auto_disable_window_start",
			"auto_disabled_reason", "auto_disabled_time", "auto_disabled_model",
			"auto_enabled", "auto_disabled",
		).First(&fresh, "id = ?", channel.Id).Error; reloadErr == nil {
			channel.AutoDisableCount = fresh.AutoDisableCount
			channel.AutoDisableWindowStart = fresh.AutoDisableWindowStart
			channel.AutoDisabledReason = fresh.AutoDisabledReason
			channel.AutoDisabledTime = fresh.AutoDisabledTime
			channel.AutoDisabledModel = fresh.AutoDisabledModel
			// auto_enabled / auto_disabled 是前端可显式编辑的字段：仅当 rawBody 未提供时才用 DB 最新值
			if _, exists := rawBody["auto_enabled"]; !exists {
				channel.AutoEnabled = fresh.AutoEnabled
			}
			if _, exists := rawBody["auto_disabled"]; !exists {
				channel.AutoDisabled = fresh.AutoDisabled
			}
		} else {
			logger.SysError(fmt.Sprintf("UpdateChannel: failed to reload internal fields for channel %d: %s", channel.Id, reloadErr.Error()))
		}
	}

	// 处理多密钥渠道
	if channel.MultiKeyInfo.IsMultiKey {
		updateMultiKeyChannel(c.Request.Context(), &channel, existingChannel, &requestData)
	}

	changedFields := make([]string, 0, len(rawBody))
	for k := range rawBody {
		changedFields = append(changedFields, k)
	}
	auditlog.SetAction(c, "channel.update")
	auditlog.SetResource(c, "channel", strconv.Itoa(channel.Id))
	auditlog.SetDetail(c, map[string]any{
		"name":           channel.Name,
		"type":           channel.Type,
		"status":         channel.Status,
		"changed_fields": changedFields,
	})
	err = channel.Update()
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    channel,
	})
}

// GetChannelModelsById 根据渠道ID获取该渠道配置的所有模型
func GetChannelModelsById(c *gin.Context) {
	idStr := c.Query("id")
	if idStr == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Missing channel id parameter",
		})
		return
	}

	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid channel id: " + err.Error(),
		})
		return
	}

	// 调用模型层函数获取渠道的模型列表
	supportedModels, err := model.GetChannelModelsbyId(id)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Failed to get channel models: " + err.Error(),
		})
		return
	}

	if len(supportedModels) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "No models configured for this channel",
		})
		return
	}

	// 构造返回的模型数据
	var modelData []gin.H
	for _, modelName := range supportedModels {
		modelData = append(modelData, gin.H{
			"id":       modelName,
			"object":   "model",
			"created":  time.Now().Unix(),
			"owned_by": fmt.Sprintf("channel-%d", id),
		})
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("Channel #%d has %d configured models: %v", id, len(supportedModels), supportedModels))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    modelData,
	})
}

// ==================== 多Key渠道管理API ====================

// GetChannelKeyStats 获取渠道的Key统计信息
func GetChannelKeyStats(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid channel id",
		})
		return
	}

	channel, err := model.GetChannelById(id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	stats := channel.GetKeyStats()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    stats,
	})
}

// GetChannelKeyDetails 获取渠道的详细Key信息
func GetChannelKeyDetails(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid channel id",
		})
		return
	}

	channel, err := model.GetChannelById(id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	keys := channel.ParseKeys()

	// 获取分页参数
	pageStr := c.Query("page")
	pageSizeStr := c.Query("page_size")
	statusFilter := c.Query("status")

	page, _ := strconv.Atoi(pageStr)
	if page < 1 {
		page = 1
	}
	pageSize, _ := strconv.Atoi(pageSizeStr)
	if pageSize < 1 || pageSize > 100 { // 限制最大页面大小
		pageSize = 20
	}

	var filteredIndices []int
	for i := range keys {
		status := channel.GetKeyStatus(i)
		// 状态过滤
		if statusFilter != "" {
			filterStatus, _ := strconv.Atoi(statusFilter)
			if status != filterStatus {
				continue
			}
		}
		filteredIndices = append(filteredIndices, i)
	}

	totalCount := len(filteredIndices)
	startIndex := (page - 1) * pageSize
	endIndex := startIndex + pageSize

	if startIndex >= totalCount {
		startIndex = totalCount
		endIndex = totalCount
	}
	if endIndex > totalCount {
		endIndex = totalCount
	}

	var keyDetails []gin.H
	for _, i := range filteredIndices[startIndex:endIndex] {
		status := channel.GetKeyStatus(i)
		var statusText string
		switch status {
		case 1:
			statusText = "已启用"
		case 2:
			statusText = "手动禁用"
		case 3:
			statusText = "自动禁用"
		default:
			statusText = "未知状态"
		}

		// 获取Key元数据
		metadata := model.KeyMetadata{}
		if channel.MultiKeyInfo.KeyMetadata != nil {
			if meta, exists := channel.MultiKeyInfo.KeyMetadata[i]; exists {
				metadata = meta
			}
		}

		keyDetails = append(keyDetails, gin.H{
			"index":          i,
			"status":         status,
			"status_text":    statusText,
			"balance":        metadata.Balance,
			"usage":          metadata.Usage,
			"last_used":      metadata.LastUsed,
			"import_batch":   metadata.ImportBatch,
			"note":           metadata.Note,
			"disable_reason": metadata.DisabledReason,
			"disable_time":   metadata.DisabledTime,
			"disabled_model": metadata.DisabledModel,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"channel_id":     channel.Id,
			"channel_name":   channel.Name,
			"is_multi_key":   channel.MultiKeyInfo.IsMultiKey,
			"selection_mode": channel.MultiKeyInfo.KeySelectionMode,
			"total_keys":     len(keys),
			"keys":           keyDetails,
			"total_count":    totalCount,
			"page":           page,
			"page_size":      pageSize,
			"total_pages":    (totalCount + pageSize - 1) / pageSize,
		},
	})
}

// BatchImportChannelKeys 批量导入渠道Keys
func BatchImportChannelKeys(c *gin.Context) {
	type ImportRequest struct {
		ChannelId int      `json:"channel_id" binding:"required"`
		Keys      []string `json:"keys" binding:"required"`
		Mode      int      `json:"mode"` // 0=覆盖, 1=追加
	}

	var req ImportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid request: " + err.Error(),
		})
		return
	}

	if len(req.Keys) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "No keys provided",
		})
		return
	}

	channel, err := model.GetChannelById(req.ChannelId, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	// 验证并清理Keys
	var validKeys []string
	for _, key := range req.Keys {
		if trimmedKey := strings.TrimSpace(key); trimmedKey != "" {
			validKeys = append(validKeys, trimmedKey)
		}
	}

	if len(validKeys) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "No valid keys provided",
		})
		return
	}

	auditlog.SetAction(c, "channel.keys_import")
	auditlog.SetResource(c, "channel", strconv.Itoa(req.ChannelId))
	auditlog.SetDetail(c, map[string]any{"channel_name": channel.Name, "imported_count": len(validKeys), "mode": req.Mode})
	// 执行批量导入
	mode := model.BatchImportMode(req.Mode)
	err = channel.BatchImportKeys(validKeys, mode)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Failed to import keys: " + err.Error(),
		})
		return
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("User imported %d keys to channel %d with mode %d", len(validKeys), req.ChannelId, req.Mode))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Successfully imported %d keys", len(validKeys)),
		"data": gin.H{
			"imported_count": len(validKeys),
			"mode":           req.Mode,
		},
	})
}

// ToggleChannelKey 切换单个Key的状态
func ToggleChannelKey(c *gin.Context) {
	type ToggleRequest struct {
		ChannelId int  `json:"channel_id" binding:"required"`
		KeyIndex  *int `json:"key_index" binding:"required"`
		Enabled   bool `json:"enabled"`
	}

	var req ToggleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid request: " + err.Error(),
		})
		return
	}

	channel, err := model.GetChannelById(req.ChannelId, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	if req.KeyIndex == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Key index is required",
		})
		return
	}

	auditlog.SetAction(c, "channel.key_toggle")
	auditlog.SetResource(c, "channel", strconv.Itoa(req.ChannelId))
	auditlog.SetDetail(c, map[string]any{"channel_name": channel.Name, "key_index": *req.KeyIndex, "enabled": req.Enabled})
	err = channel.ToggleKeyStatus(*req.KeyIndex, req.Enabled)
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Failed to toggle key status: " + err.Error(),
		})
		return
	}

	action := "disabled"
	if req.Enabled {
		action = "enabled"
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("Key %d in channel %d %s", *req.KeyIndex, req.ChannelId, action))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Key %s successfully", action),
	})
}

// BatchToggleChannelKeys 批量切换Keys状态
func BatchToggleChannelKeys(c *gin.Context) {
	type BatchToggleRequest struct {
		ChannelId  int   `json:"channel_id" binding:"required"`
		KeyIndices []int `json:"key_indices" binding:"required"`
		Enabled    bool  `json:"enabled"`
	}

	var req BatchToggleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid request: " + err.Error(),
		})
		return
	}

	if len(req.KeyIndices) == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "No key indices provided",
		})
		return
	}

	channel, err := model.GetChannelById(req.ChannelId, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	auditlog.SetAction(c, "channel.keys_batch_toggle")
	auditlog.SetResource(c, "channel", strconv.Itoa(req.ChannelId))
	auditlog.SetDetail(c, map[string]any{"channel_name": channel.Name, "key_indices": req.KeyIndices, "enabled": req.Enabled})
	err = channel.BatchToggleKeyStatus(req.KeyIndices, req.Enabled)
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Failed to batch toggle keys: " + err.Error(),
		})
		return
	}

	action := "disabled"
	if req.Enabled {
		action = "enabled"
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("Batch %s %d keys in channel %d", action, len(req.KeyIndices), req.ChannelId))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Successfully %s %d keys", action, len(req.KeyIndices)),
	})
}

// ToggleChannelKeysByBatch 按批次切换Keys状态
func ToggleChannelKeysByBatch(c *gin.Context) {
	type BatchToggleRequest struct {
		ChannelId int    `json:"channel_id" binding:"required"`
		BatchId   string `json:"batch_id" binding:"required"`
		Enabled   bool   `json:"enabled"`
	}

	var req BatchToggleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid request: " + err.Error(),
		})
		return
	}

	channel, err := model.GetChannelById(req.ChannelId, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	auditlog.SetAction(c, "channel.keys_batch_toggle")
	auditlog.SetResource(c, "channel", strconv.Itoa(req.ChannelId))
	auditlog.SetDetail(c, map[string]any{"channel_name": channel.Name, "batch_id": req.BatchId, "enabled": req.Enabled})
	err = channel.ToggleKeysByBatch(req.BatchId, req.Enabled)
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Failed to toggle keys by batch: " + err.Error(),
		})
		return
	}

	action := "disabled"
	if req.Enabled {
		action = "enabled"
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("Batch %s keys with batch_id %s in channel %d", action, req.BatchId, req.ChannelId))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Successfully %s keys in batch %s", action, req.BatchId),
	})
}

// UpdateChannelMultiKeySettings 更新渠道多Key设置
func UpdateChannelMultiKeySettings(c *gin.Context) {
	type SettingsRequest struct {
		ChannelId        int                    `json:"channel_id" binding:"required"`
		IsMultiKey       bool                   `json:"is_multi_key"`
		KeySelectionMode model.KeySelectionMode `json:"key_selection_mode"`
	}

	var req SettingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid request: " + err.Error(),
		})
		return
	}

	channel, err := model.GetChannelById(req.ChannelId, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	// 更新多Key设置
	channel.MultiKeyInfo.IsMultiKey = req.IsMultiKey
	channel.MultiKeyInfo.KeySelectionMode = req.KeySelectionMode

	// 如果禁用多Key模式，重置相关设置
	if !req.IsMultiKey {
		channel.MultiKeyInfo.KeyStatusList = make(map[int]int)
		channel.MultiKeyInfo.KeyMetadata = make(map[int]model.KeyMetadata)
		channel.MultiKeyInfo.PollingIndex = 0
	}

	auditlog.SetAction(c, "channel.multi_key_settings_update")
	auditlog.SetResource(c, "channel", strconv.Itoa(req.ChannelId))
	auditlog.SetDetail(c, map[string]any{"channel_name": channel.Name, "is_multi_key": req.IsMultiKey, "key_selection_mode": req.KeySelectionMode})
	err = channel.Update()
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Failed to update channel settings: " + err.Error(),
		})
		return
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("Updated multi-key settings for channel %d: multi_key=%v, mode=%d", req.ChannelId, req.IsMultiKey, req.KeySelectionMode))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Channel settings updated successfully",
		"data": gin.H{
			"is_multi_key":       channel.MultiKeyInfo.IsMultiKey,
			"key_selection_mode": channel.MultiKeyInfo.KeySelectionMode,
		},
	})
}

// RetryChannelKey 手动重试特定渠道的Key
func RetryChannelKey(c *gin.Context) {
	type RetryRequest struct {
		ChannelId int  `json:"channel_id" binding:"required"`
		KeyIndex  *int `json:"key_index" binding:"required"`
	}

	var req RetryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid request: " + err.Error(),
		})
		return
	}

	channel, err := model.GetChannelById(req.ChannelId, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	if !channel.MultiKeyInfo.IsMultiKey {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "This channel is not in multi-key mode",
		})
		return
	}

	if req.KeyIndex == nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Key index is required",
		})
		return
	}

	auditlog.SetAction(c, "channel.key_retry")
	auditlog.SetResource(c, "channel", strconv.Itoa(req.ChannelId))
	auditlog.SetDetail(c, map[string]any{"channel_name": channel.Name, "key_index": *req.KeyIndex})
	// 重新启用该Key
	err = channel.ToggleKeyStatus(*req.KeyIndex, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Failed to enable key: " + err.Error(),
		})
		return
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("Manually retried key %d in channel %d", *req.KeyIndex, req.ChannelId))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "Key enabled and ready for retry",
	})
}

// GetChannelKeyHealthStatus 获取渠道Key健康状态
func GetChannelKeyHealthStatus(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid channel id",
		})
		return
	}

	channel, err := model.GetChannelById(id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	if !channel.MultiKeyInfo.IsMultiKey {
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
			"data": gin.H{
				"is_multi_key": false,
				"channel_health": map[string]interface{}{
					"status": channel.Status,
					"health": "single_key_mode",
				},
			},
		})
		return
	}

	keys := channel.ParseKeys()
	healthStatus := make([]gin.H, len(keys))

	enabledCount := 0
	disabledCount := 0
	autoDisabledCount := 0

	for i := range keys {
		status := channel.GetKeyStatus(i)
		var statusText string
		switch status {
		case 1:
			statusText = "已启用"
			enabledCount++
		case 2:
			statusText = "手动禁用"
			disabledCount++
		case 3:
			statusText = "自动禁用"
			autoDisabledCount++
		default:
			statusText = "未知状态"
		}

		// 获取Key元数据
		metadata := model.KeyMetadata{}
		if channel.MultiKeyInfo.KeyMetadata != nil {
			if meta, exists := channel.MultiKeyInfo.KeyMetadata[i]; exists {
				metadata = meta
			}
		}

		healthStatus[i] = gin.H{
			"index":        i,
			"status":       status,
			"status_text":  statusText,
			"usage":        metadata.Usage,
			"last_used":    metadata.LastUsed,
			"health_score": calculateKeyHealthScore(metadata, status),
		}
	}

	// 计算整体健康状态
	totalKeys := len(keys)
	healthyRatio := float64(enabledCount) / float64(totalKeys)

	var overallHealth string
	if healthyRatio >= 0.8 {
		overallHealth = "excellent"
	} else if healthyRatio >= 0.6 {
		overallHealth = "good"
	} else if healthyRatio >= 0.4 {
		overallHealth = "fair"
	} else if healthyRatio > 0 {
		overallHealth = "poor"
	} else {
		overallHealth = "critical"
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"channel_id":         channel.Id,
			"channel_name":       channel.Name,
			"is_multi_key":       true,
			"selection_mode":     channel.MultiKeyInfo.KeySelectionMode,
			"total_keys":         totalKeys,
			"enabled_keys":       enabledCount,
			"disabled_keys":      disabledCount,
			"auto_disabled_keys": autoDisabledCount,
			"healthy_ratio":      healthyRatio,
			"overall_health":     overallHealth,
			"keys_health":        healthStatus,
		},
	})
}

// calculateKeyHealthScore 计算Key的健康分数
func calculateKeyHealthScore(metadata model.KeyMetadata, status int) int {
	if status != 1 { // 如果不是启用状态
		return 0
	}

	score := 100

	// 根据使用频率调整分数（使用次数过多可能意味着负载过重）
	if metadata.Usage > 10000 {
		score -= 20
	} else if metadata.Usage > 5000 {
		score -= 10
	}

	// 根据最后使用时间调整分数（长时间未使用的Key可能有问题）
	if metadata.LastUsed > 0 {
		daysSinceLastUse := (time.Now().Unix() - metadata.LastUsed) / 86400
		if daysSinceLastUse > 7 {
			score -= 30
		} else if daysSinceLastUse > 3 {
			score -= 15
		}
	}

	if score < 0 {
		score = 0
	}

	return score
}

// FixMultiKeyChannelStatus 修复多密钥渠道的状态初始化问题
func FixMultiKeyChannelStatus(c *gin.Context) {
	var params struct {
		Id int `json:"id"`
	}
	if err := c.ShouldBindJSON(&params); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无效的参数",
		})
		return
	}

	channel, err := model.GetChannelById(params.Id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "渠道不存在",
		})
		return
	}

	if !channel.MultiKeyInfo.IsMultiKey {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "该渠道不是多密钥聚合渠道",
		})
		return
	}

	auditlog.SetAction(c, "channel.multi_key_fix_status")
	auditlog.SetResource(c, "channel", strconv.Itoa(params.Id))
	auditlog.SetDetail(c, map[string]any{"channel_name": channel.Name})
	err = channel.FixMultiKeyStatus()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "多密钥状态修复成功",
	})
}

func DeleteDisabledKeys(c *gin.Context) {
	var params struct {
		Id int `json:"id"`
	}
	if err := c.ShouldBindJSON(&params); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无效的参数",
		})
		return
	}

	channel, err := model.GetChannelById(params.Id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	if !channel.MultiKeyInfo.IsMultiKey {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "该渠道不是多密钥渠道",
		})
		return
	}

	auditlog.SetAction(c, "channel.keys_delete_disabled")
	auditlog.SetResource(c, "channel", strconv.Itoa(params.Id))
	auditlog.SetDetail(c, map[string]any{"channel_name": channel.Name})
	err = channel.DeleteDisabledKeys()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "成功删除所有禁用密钥",
	})
}

// CopyChannel 复制渠道，复制后的渠道默认是禁用状态
func CopyChannel(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid channel id",
		})
		return
	}

	// 获取原渠道信息（包含密钥）
	originChannel, err := model.GetChannelById(id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	// 创建新渠道（复制所有信息）
	newChannel := *originChannel
	newChannel.Id = 0 // 让数据库自动生成ID
	newChannel.CreatedTime = helper.GetTimestamp()
	newChannel.Name = originChannel.Name + "_复制"
	newChannel.Status = common.ChannelStatusManuallyDisabled // 复制后默认禁用
	newChannel.TestTime = 0
	newChannel.ResponseTime = 0
	newChannel.UsedQuota = 0
	newChannel.Balance = 0
	newChannel.BalanceUpdatedTime = 0

	// 清除自动禁用相关信息
	newChannel.AutoDisabledReason = nil
	newChannel.AutoDisabledTime = nil
	newChannel.AutoDisabledModel = nil

	// 如果是多Key渠道，重置轮询索引
	if newChannel.MultiKeyInfo.IsMultiKey {
		newChannel.MultiKeyInfo.PollingIndex = 0
	}

	auditlog.SetAction(c, "channel.copy")
	auditlog.SetResource(c, "channel", strconv.Itoa(originChannel.Id))
	auditlog.SetDetail(c, map[string]any{"origin_name": originChannel.Name, "new_name": newChannel.Name})
	// 插入新渠道
	err = newChannel.Insert()
	if err != nil {
		auditlog.SetSuccess(c, false)
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Failed to copy channel: " + err.Error(),
		})
		return
	}
	auditlog.SetDetail(c, map[string]any{"new_channel_id": newChannel.Id})

	logger.Info(c.Request.Context(), fmt.Sprintf("Copied channel %d (%s) to new channel %d (%s)", originChannel.Id, originChannel.Name, newChannel.Id, newChannel.Name))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "渠道复制成功",
		"data": gin.H{
			"id":   newChannel.Id,
			"name": newChannel.Name,
		},
	})
}

// ClearChannelQuota 清空渠道使用配额
func ClearChannelQuota(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Invalid channel id",
		})
		return
	}

	channel, err := model.GetChannelById(id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Channel not found: " + err.Error(),
		})
		return
	}

	auditlog.SetAction(c, "channel.clear_quota")
	auditlog.SetResource(c, "channel", strconv.Itoa(channel.Id))
	auditlog.SetDetail(c, map[string]any{"channel_name": channel.Name})
	// 清空使用配额
	err = channel.ClearUsedQuota()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "Failed to clear used quota: " + err.Error(),
		})
		return
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("Cleared used quota for channel %d (%s)", channel.Id, channel.Name))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": fmt.Sprintf("Successfully cleared used quota for channel %s", channel.Name),
		"data": gin.H{
			"channel_id":   channel.Id,
			"channel_name": channel.Name,
			"used_quota":   0,
		},
	})
}

// ==================== 获取上游模型列表 API ====================

// OpenAIModelsResponse OpenAI /v1/models 接口返回结构
type OpenAIModelsResponse struct {
	Data []struct {
		ID      string `json:"id"`
		Object  string `json:"object"`
		OwnedBy string `json:"owned_by"`
	} `json:"data"`
}

// buildModelsURL 根据渠道类型构建获取模型列表的URL
func buildModelsURL(channelType int, baseURL string) string {
	if baseURL == "" {
		if channelType >= 0 && channelType < len(common.ChannelBaseURLs) {
			baseURL = common.ChannelBaseURLs[channelType]
		}
	}

	// 移除末尾的斜杠
	baseURL = strings.TrimSuffix(baseURL, "/")

	switch channelType {
	case common.ChannelTypeGemini:
		return fmt.Sprintf("%s/v1beta/openai/models", baseURL)
	case common.ChannelTypeAli:
		return fmt.Sprintf("%s/compatible-mode/v1/models", baseURL)
	default:
		return fmt.Sprintf("%s/v1/models", baseURL)
	}
}

// getAuthHeader 根据渠道类型构建模型列表拉取的认证头
func getAuthHeader(channelType int, key string) http.Header {
	headers := make(http.Header)
	switch channelType {
	case common.ChannelTypeAnthropic:
		headers.Set("x-api-key", key)
		headers.Set("anthropic-version", "2023-06-01")
	default:
		headers.Set("Authorization", "Bearer "+key)
	}
	return headers
}

// channelTypeNeedsSpecialFetch 返回该渠道类型是否需要走专有路径拉取模型列表（非 /v1/models）。
func channelTypeNeedsSpecialFetch(channelType int) bool {
	switch channelType {
	case common.ChannelTypeAwsClaude, common.ChannelTypeVertexAI:
		return true
	}
	return false
}

// FetchModels 获取上游API的模型列表（用于新建渠道）
func FetchModels(c *gin.Context) {
	var req struct {
		BaseURL string `json:"base_url"`
		Type    int    `json:"type"`
		Key     string `json:"key"`
		Config  string `json:"config"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "参数错误: " + err.Error(),
		})
		return
	}

	// 密钥不能为空
	key := strings.TrimSpace(req.Key)
	if key == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "密钥不能为空",
		})
		return
	}

	// 如果密钥包含换行符，只使用第一个
	if strings.Contains(key, "\n") {
		key = strings.Split(key, "\n")[0]
		key = strings.TrimSpace(key)
	}

	if err := validateChannelBaseURL(req.BaseURL); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "渠道上游地址不合法: " + err.Error(),
		})
		return
	}

	// AWS Bedrock / Vertex AI 需要走专有路径
	if channelTypeNeedsSpecialFetch(req.Type) {
		tmpChannel := &model.Channel{
			Type:   req.Type,
			Key:    key,
			Config: req.Config,
		}
		if req.BaseURL != "" {
			tmpChannel.BaseURL = &req.BaseURL
		}
		var models []string
		var fetchErr error
		switch req.Type {
		case common.ChannelTypeAwsClaude:
			models, fetchErr = fetchBedrockModelList(tmpChannel)
		case common.ChannelTypeVertexAI:
			models, fetchErr = fetchVertexAIModelList(tmpChannel)
		}
		if fetchErr != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "获取模型列表失败: " + fetchErr.Error(),
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
			"data":    models,
		})
		return
	}

	url := buildModelsURL(req.Type, req.BaseURL)
	headers := getAuthHeader(req.Type, key)

	models, err := fetchModelsFromURL(url, headers)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "获取模型列表失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    models,
	})
}

// FetchUpstreamModels 获取已有渠道的上游模型列表
func FetchUpstreamModels(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无效的渠道ID",
		})
		return
	}

	channel, err := model.GetChannelById(id, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "渠道不存在: " + err.Error(),
		})
		return
	}

	// AWS Bedrock / Vertex AI 走专有路径
	if channelTypeNeedsSpecialFetch(channel.Type) {
		var models []string
		var fetchErr error
		switch channel.Type {
		case common.ChannelTypeAwsClaude:
			models, fetchErr = fetchBedrockModelList(channel)
		case common.ChannelTypeVertexAI:
			models, fetchErr = fetchVertexAIModelList(channel)
		}
		if fetchErr != nil {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"message": "获取模型列表失败: " + fetchErr.Error(),
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
			"data":    models,
		})
		return
	}

	// 通用 /v1/models 路径
	key := selectChannelKey(channel)
	if key == "" {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "渠道密钥为空",
		})
		return
	}

	baseURL := ""
	if channel.BaseURL != nil {
		baseURL = *channel.BaseURL
	}
	if err := validateChannelBaseURL(baseURL); err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "渠道上游地址不合法: " + err.Error(),
		})
		return
	}

	url := buildModelsURL(channel.Type, baseURL)
	headers := getAuthHeader(channel.Type, key)

	models, err := fetchModelsFromURL(url, headers)
	if err != nil && channel.Type == common.ChannelTypeAnthropic {
		fallbackHeaders := make(http.Header)
		fallbackHeaders.Set("Authorization", "Bearer "+key)
		if m, e := fetchModelsFromURL(url, fallbackHeaders); e == nil {
			models, err = m, nil
		}
	}
	if err != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "获取模型列表失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    models,
	})
}

// fetchModelsFromURL 从指定URL获取模型列表
func fetchModelsFromURL(url string, headers http.Header) ([]string, error) {
	if err := helper.ValidateOutboundURL(url); err != nil {
		return nil, fmt.Errorf("目标地址不合法: %w", err)
	}
	client := helper.NewSafeHTTPClient(30 * time.Second)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("请求返回错误状态码: %d", resp.StatusCode)
	}

	var result OpenAIModelsResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("解析响应失败: %w", err)
	}

	modelSet := make(map[string]bool)
	var models []string
	for _, m := range result.Data {
		id := m.ID
		// Gemini 模型ID需要去掉 "models/" 前缀
		id = strings.TrimPrefix(id, "models/")
		if id != "" && !modelSet[id] {
			modelSet[id] = true
			models = append(models, id)
		}
	}

	return models, nil
}
