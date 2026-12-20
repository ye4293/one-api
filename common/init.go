package common

import (
	"flag"
	"fmt"
	"github.com/songquanpeng/one-api/common/config"
	"github.com/songquanpeng/one-api/common/logger"
	"log"
	"os"
	"path/filepath"
	"testing"
)

var (
	Port         = flag.Int("port", 3000, "the listening port")
	PrintVersion = flag.Bool("version", false, "print version and exit")
	PrintHelp    = flag.Bool("help", false, "print help and exit")
	LogDir       = flag.String("log-dir", "./logs", "specify the log directory")
)

func printHelp() {
	fmt.Println("One API " + Version + " - All in one API service for OpenAI API.")
	fmt.Println("Copyright (C) 2023 JustSong. All rights reserved.")
	fmt.Println("GitHub: https://github.com/songquanpeng/one-api")
	fmt.Println("Usage: one-api [--port <port>] [--log-dir <log directory>] [--version] [--help]")
}

func init() {
	// 跳过测试二进制：go test 生成的二进制会在 testing.Main 里自行注册 -test.* 标志，
	// 那个时机晚于 init()。若在 init 里 flag.Parse() 会遇到未注册的 -test.* 而 os.Exit(2)，
	// 导致本项目所有依赖 common 包的单元测试无法运行。
	// testing.Testing() 是 Go 1.21+ 标准 API，只在 testing.Main 驱动的二进制里返回 true。
	if testing.Testing() {
		return
	}

	flag.Parse()

	if *PrintVersion {
		fmt.Println(Version)
		os.Exit(0)
	}

	if *PrintHelp {
		printHelp()
		os.Exit(0)
	}

	if secret := os.Getenv("SESSION_SECRET"); secret != "" {
		if secret == "random_string" || secret == "random_string_here" || len(secret) < 32 {
			logger.SysError("SESSION_SECRET 必须为至少 32 字符的随机值，拒绝使用弱密钥")
			os.Exit(1)
		}
		config.SessionSecret = secret
	}
	if os.Getenv("SQLITE_PATH") != "" {
		SQLitePath = os.Getenv("SQLITE_PATH")
	}
	if *LogDir != "" {
		var err error
		*LogDir, err = filepath.Abs(*LogDir)
		if err != nil {
			log.Fatal(err)
		}
		if _, err := os.Stat(*LogDir); os.IsNotExist(err) {
			err = os.Mkdir(*LogDir, 0777)
			if err != nil {
				log.Fatal(err)
			}
		}
		logger.LogDir = *LogDir
	}
}
