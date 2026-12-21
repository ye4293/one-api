package model

import (
	"bytes"
	"strings"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAuditStorageAndHistoricalReadsRedactMFA(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldDB := DB
	DB = db
	t.Cleanup(func() { DB = oldDB; _ = connection.Close() })
	if err := db.AutoMigrate(&UserAuditLog{}); err != nil {
		t.Fatal(err)
	}
	record := UserAuditLog{Action: "auth.reauth", Detail: `{"totp_code":"654321","secret":"synthetic-mfa-secret"}`}
	RecordUserAudit(&record)
	var stored UserAuditLog
	if err := db.First(&stored, record.Id).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored.Detail, "654321") || strings.Contains(stored.Detail, "synthetic-mfa-secret") {
		t.Fatal("最终数据库写入边界必须完整打码 MFA")
	}
	// 模拟旧版本留下的历史记录，读取时也不能重新暴露明文。
	historical := UserAuditLog{Action: "auth.reauth", Detail: `{"totpCode":"654321"}`, ErrorMsg: "totpSecret=synthetic-mfa-secret"}
	if err := db.Create(&historical).Error; err != nil {
		t.Fatal(err)
	}
	detail, err := GetUserAuditLogById(historical.Id)
	if err != nil {
		t.Fatal(err)
	}
	list, _, err := GetUserAuditLogs(AuditLogFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, log := range append(list, *detail) {
		if strings.Contains(log.Detail, "654321") || strings.Contains(log.ErrorMsg, "synthetic-mfa-secret") {
			t.Fatal("历史审计列表和详情返回前必须脱敏 MFA")
		}
	}
}

func TestDatabaseDebugLoggerDoesNotPrintMFAParameters(t *testing.T) {
	var output bytes.Buffer
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: databaseLogger(&output)})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	if err := db.AutoMigrate(&User{}); err != nil {
		t.Fatal(err)
	}
	user := User{Username: "mfa-sql", TotpSecret: "synthetic-mfa-secret"}
	if err := db.Debug().Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Debug().Model(&user).Update("totp_secret", "rotated-mfa-secret").Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output.String(), "synthetic-mfa-secret") || strings.Contains(output.String(), "rotated-mfa-secret") {
		t.Fatal("SQL 调试日志不得打印 MFA 密钥绑定参数")
	}
	if !strings.Contains(output.String(), "INSERT") || !strings.Contains(output.String(), "UPDATE") || !strings.Contains(output.String(), "?") {
		t.Fatal("SQL 调试日志应保留参数化语句结构")
	}
}
