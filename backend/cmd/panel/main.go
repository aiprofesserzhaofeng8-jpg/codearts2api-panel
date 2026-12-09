// CodeArts2API 把本机 CodeArts Agent（华为云码道 / CodeArts Doer for Coding）
// 桌面端的上游模型服务，逆向复刻成一个 OpenAI 兼容的 Go 网关。
//
// 复用桌面端已登录的 STS 临时凭据（DPAPI + AES-GCM 解出），
// 用华为云 SDK-HMAC-SHA256 签名直连 inferhub；纯 Go 标准库实现。
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"codearts2api/internal/app"
	"codearts2api/internal/codearts"
	"codearts2api/internal/storage"
)

// version 由构建时注入：-ldflags "-X main.version=1.0.0"
var version = "0.3.0-dev"

func main() {
	var (
		logFormat       = flag.String("log-format", envOr("CODEARTS_LOG_FORMAT", "text"), "结构化事件格式（text/json）")
		host            = flag.String("host", envOr("CODEARTS_HOST", "127.0.0.1"), "监听地址")
		port            = flag.Int("port", envInt("CODEARTS_PORT", 10087), "监听端口")
		dataPath        = flag.String("data", envOr("CODEARTS_DATA_PATH", ""), "状态文件路径（默认在可执行文件同目录）")
		userData        = flag.String("user-data", envOr("CODEARTS_USER_DATA", ""), "CodeArts Agent 的 User Data 目录（留空自动探测）")
		importOnly      = flag.Bool("import", false, "仅执行一次桌面端凭据导入后退出")
		exportPath      = flag.String("export-session", "", "把本机登录态导出为 session JSON（路径，或用 - 输出到 stdout）后退出")
		noImport        = flag.Bool("no-import", false, "启动时不自动导入桌面端登录态")
		noRefresh       = flag.Bool("no-refresh", false, "禁止网关自行续期（只读 IDE 会话）")
		adminPw         = flag.String("admin-password", envOr("CODEARTS_ADMIN_PASSWORD", ""), "管理密码（非空时覆盖状态文件中的设置）")
		anon            = flag.Bool("allow-anonymous", envBool("CODEARTS_ALLOW_ANONYMOUS"), "已弃用：所有模型请求均须有效分组密钥")
		showVer         = flag.Bool("version", false, "打印版本后退出")
		checkMigration  = flag.String("check-state-migration", "", "只读检查状态迁移后退出")
		migrateDir      = flag.String("migrate-state-dir", "", "离线迁移已停写的数据目录")
		migrationOutput = flag.String("migration-output-dir", "", "迁移输出目录（须不存在）")
	)
	flag.Parse()
	if *checkMigration != "" || *migrateDir != "" || *migrationOutput != "" {
		var report storage.ModelMigrationReport
		var err error
		if *checkMigration != "" && *migrateDir == "" && *migrationOutput == "" {
			report, err = storage.CheckStateMigration(*checkMigration)
		} else if *checkMigration == "" && *migrateDir != "" && *migrationOutput != "" {
			report, err = storage.MigrateStateDirectory(*migrateDir, *migrationOutput)
		} else {
			fmt.Fprintln(os.Stderr, "迁移参数组合无效")
			os.Exit(1)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "迁移未完成：", err)
			os.Exit(1)
		}
		if err = json.NewEncoder(os.Stdout).Encode(report); err != nil {
			os.Exit(1)
		}
		if !report.Ready {
			os.Exit(2)
		}
		return
	}

	if *showVer {
		fmt.Println("codearts2api", version)
		return
	}

	if *dataPath == "" {
		*dataPath = defaultDataPath()
	}

	if err := storage.CheckInstallationPath(*dataPath); err != nil {
		log.Fatalf("安装状态不完整: %v", err)
	}
	st, err := storage.Open(*dataPath)
	if err != nil {
		log.Fatalf("打开状态文件失败: %v", err)
	}
	log.Printf("状态文件: %s", st.Path())

	if *importOnly {
		runImport(st, *userData)
		return
	}
	if *exportPath != "" {
		runExportSession(*userData, *exportPath)
		return
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(stop)
	if _, err := os.Stat(st.Path()); errors.Is(err, os.ErrNotExist) {
		if *adminPw == "" {
			completed, err := app.RunInitialSetup(st, app.Options{Host: *host, Port: *port, Version: version}, stop)
			if err != nil {
				log.Fatalf("初始安装失败: %v", err)
			}
			if !completed {
				return
			}
		} else {
			accessPath, err := bootstrapAccess(st, *adminPw)
			if err != nil {
				log.Fatalf("初始化访问密钥失败: %v", err)
			}
			log.Printf("首次启动：管理员密码和 API 密钥已保存至 %s（仅文件所有者可读）", accessPath)
		}
	}

	// 命令行 / 环境变量优先级高于状态文件；设置后立即落盘。
	if *adminPw != "" {
		st.UpdateSettings(func(s *storage.Settings) { s.AdminPassword = *adminPw })
		if err := st.Save(); err != nil {
			log.Printf("保存管理密码失败: %v", err)
		} else {
			log.Printf("已启用管理密码（来自命令行 / CODEARTS_ADMIN_PASSWORD）")
		}
	}
	if *userData != "" {
		st.UpdateSettings(func(s *storage.Settings) { s.UserDataDir = *userData })
	}
	if *noRefresh {
		st.UpdateSettings(func(s *storage.Settings) {
			s.AutoRefresh = false
			s.WriteBackToIDE = false
		})
		log.Printf("已关闭网关自行续期，仅读取 IDE 会话")
	}
	if *anon {
		log.Printf("已忽略旧版匿名调用配置；请使用绑定有效分组的 API 密钥")
	}

	if st.Settings().AdminPassword == "" {
		password := codearts.RandomHex(24)
		st.UpdateSettings(func(settings *storage.Settings) { settings.AdminPassword = password })
		if err := st.Save(); err != nil {
			log.Fatalf("保存管理密码失败: %v", err)
		}
		recovery := st.Path() + ".admin-recovery.json"
		if err := os.WriteFile(recovery, []byte("{\"admin_password\":"+strconv.Quote(password)+"}\n"), 0600); err != nil {
			log.Fatalf("保存管理恢复文件失败: %v", err)
		}
		if err := os.Chmod(recovery, 0600); err != nil {
			log.Fatalf("设置恢复文件权限失败: %v", err)
		}
		log.Printf("已创建管理员密码，恢复文件: %s", recovery)
	}
	if err := st.SealInstallation(); err != nil {
		log.Fatalf("锁定初始安装失败: %v", err)
	}
	if !*noImport {
		autoImport(st, *userData)
	}
	srv, err := app.BuildWithLogFormat(st, *logFormat)
	if err != nil {
		log.Fatalf("初始化服务失败: %v", err)
	}
	runtime := app.Start(st, srv, app.Options{Host: *host, Port: *port, Version: version})

	select {
	case <-stop:
	case err := <-runtime.Errors():
		log.Fatalf("监听失败: %v", err)
	}
	runtime.Close()
}

// autoImport 在启动时尝试导入本机桌面端登录态。
func autoImport(st *storage.Store, dir string) {
	results, err := codearts.ImportFromDesktop(dir)
	if err != nil {
		log.Printf("未自动导入桌面端登录态（可在控制台手动导入）: %v", err)
		return
	}
	added, updated := 0, 0
	for _, res := range results {
		if st.UpsertAccount(res.Account) {
			added++
		} else {
			updated++
		}
	}
	if err := st.Save(); err != nil {
		log.Printf("保存账号失败: %v", err)
		return
	}
	for _, res := range results {
		log.Printf("已导入账号 %s（目录=%s，AK=%s，有效期至 %s）",
			res.Account.Name, res.Dir, codearts.Mask(res.AK), res.Expires.Local().Format("2006-01-02 15:04:05"))
	}
	log.Printf("桌面端登录态导入完成：新增 %d，更新 %d", added, updated)
}

// runImport 只做导入并打印结果。
func runImport(st *storage.Store, dir string) {
	results, err := codearts.ImportFromDesktop(dir)
	if err != nil {
		log.Fatalf("导入失败: %v", err)
	}
	added, updated := 0, 0
	for _, res := range results {
		isNew := st.UpsertAccount(res.Account)
		state := "更新"
		if isNew {
			state = "新增"
			added++
		} else {
			updated++
		}
		fmt.Printf("%s账号 %s\nUser Data: %s\nAccess Key: %s\n有效期至: %s\n可续期: %v\n\n",
			state, res.Account.Name, res.Dir, codearts.Mask(res.AK),
			res.Expires.Local().Format("2006-01-02 15:04:05"), codearts.StoredSession(res.Account).HasRefresh())
	}
	if err := st.Save(); err != nil {
		log.Fatalf("保存失败: %v", err)
	}
	fmt.Printf("共导入 %d 个账号（新增 %d，更新 %d）→ %s\n", len(results), added, updated, st.Path())
}

// runExportSession 把本机登录态导出为 session JSON。
//
// 导出的内容与「从 session JSON 导入」完全对称，可直接粘贴到另一台机器或
// 容器的控制台里；因为带着 refresh_token 与 DPoP 私钥，导入后仍能自动续期。
func runExportSession(userData, out string) {
	results, err := codearts.ImportFromDesktop(userData)
	if err != nil {
		log.Fatalf("导出失败: %v", err)
	}
	res := results[0]
	plain, err := codearts.StoredSession(res.Account).RawJSON()
	if err != nil {
		log.Fatalf("序列化失败: %v", err)
	}
	// 缩进一下，方便人工核对与粘贴
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, plain, "", "  "); err != nil {
		pretty.Write(plain)
	}

	if out == "-" {
		fmt.Println(pretty.String())
	} else {
		if err := os.WriteFile(out, pretty.Bytes(), 0o600); err != nil {
			log.Fatalf("写入 %s 失败: %v", out, err)
		}
		fmt.Printf("已导出 session JSON → %s（%d 字节）\n", out, pretty.Len())
	}
	fmt.Fprintln(os.Stderr, "\n⚠️  该文件等同于账号登录态，含 refresh_token（约 30 天）与 DPoP 私钥：")
	fmt.Fprintln(os.Stderr, "   - 不要提交到版本库、不要发给他人、不要贴到聊天里")
	fmt.Fprintf(os.Stderr, "   - 账号 %s，凭据有效期至 %s，可续期 %v\n",
		res.Account.DisplayName(),
		res.Expires.Local().Format("2006-01-02 15:04:05"),
		codearts.StoredSession(res.Account).HasRefresh())
}

// defaultDataPath 返回默认状态文件路径（可执行文件同目录）。
func defaultDataPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "codearts2api-data.json"
	}
	return filepath.Join(filepath.Dir(exe), "codearts2api-data.json")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return def
}

// envBool 读取布尔环境变量（1/true/yes/on 视为真）。
func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
