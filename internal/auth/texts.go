package auth

import "strings"

type pageText struct {
	Lang       string
	Username   string
	LoginUser  string
	Password   string
	Repeat     string
	Confirm    string
	SignIn     string
	Save       string
	Intro      string
	Expired    string
	BadUser    string
	TooShort   string
	TooLong    string
	Mismatch   string
	Failed     string
	TooMany    string
	LoginTitle string
	SetupTitle string
}

var pageTexts = map[string]pageText{
	"en": {
		Lang: "en", Username: "Admin username", LoginUser: "Username", Password: "Password",
		Repeat: "New password (at least 12 characters)", Confirm: "Confirm password", SignIn: "Sign in", Save: "Save password",
		Intro:    "No admin password is set yet. Choose one here to finish the first run. This page needs the one-time link printed by the service.",
		Expired:  "This link is no longer valid. The current one is in the service log - search for /setup?token= - and a restart prints a new one.",
		BadUser:  "Use 1 to 64 characters, with no spaces, colon or pipe.",
		TooShort: "Use at least 12 characters.", TooLong: "Use at most 1024 characters.", Mismatch: "The two entries do not match.",
		Failed: "Incorrect username or password.", TooMany: "Too many failed attempts. Try again later.",
		LoginTitle: "Sign in to Headscale",
		SetupTitle: "Set up Headscale panel",
	},
	"zh-Hans": {
		Lang: "zh-Hans", Username: "管理员用户名", LoginUser: "用户名", Password: "密码",
		Repeat: "新密码（至少 12 个字符）", Confirm: "确认密码", SignIn: "登录", Save: "保存密码",
		Intro:    "尚未设置管理员密码。在这里设置一个以完成首次启动。本页面需要服务启动时打印的一次性链接。",
		Expired:  "这个链接已失效。当前链接在服务日志里（搜索 /setup?token=），重启服务会打印新的链接。",
		BadUser:  "请使用 1 到 64 个字符，不能包含空格、冒号或竖线。",
		TooShort: "请至少使用 12 个字符。", TooLong: "最多使用 1024 个字符。", Mismatch: "两次输入不一致。",
		Failed: "用户名或密码错误。", TooMany: "尝试失败次数过多，请稍后再试。",
		LoginTitle: "登录 Headscale",
		SetupTitle: "设置 Headscale 面板",
	},
	"zh-Hant": {
		Lang: "zh-Hant", Username: "管理員使用者名稱", LoginUser: "使用者名稱", Password: "密碼",
		Repeat: "新密碼（至少 12 個字元）", Confirm: "確認密碼", SignIn: "登入", Save: "儲存密碼",
		Intro:    "尚未設定管理員密碼。在這裡設定一個以完成首次啟動。本頁面需要服務啟動時印出的連結。",
		Expired:  "這個連結已失效。目前連結在服務日誌裡（搜尋 /setup?token=），重新啟動服務會印出新的連結。",
		BadUser:  "請使用 1 到 64 個字元，不能包含空格、冒號或豎線。",
		TooShort: "請至少使用 12 個字元。", TooLong: "最多使用 1024 個字元。", Mismatch: "兩次輸入不一致。",
		Failed: "使用者名稱或密碼錯誤。", TooMany: "嘗試失敗次數過多，請稍後再試。",
		LoginTitle: "登入 Headscale",
		SetupTitle: "設定 Headscale 面板",
	},
}

func textFor(header string) pageText {
	lang := strings.ToLower(header)
	switch {
	case strings.Contains(lang, "zh-tw") || strings.Contains(lang, "zh-hant") || strings.Contains(lang, "hant"):
		return pageTexts["zh-Hant"]
	case strings.Contains(lang, "zh"):
		return pageTexts["zh-Hans"]
	default:
		return pageTexts["en"]
	}
}

type pageData struct {
	Base          string
	Nonce         string
	Next          string
	CSRF          string
	Token         string
	UsernameValue string
	Setup         bool
	Failed        bool
	RateLimited   bool
	Expired       bool
	Problem       string
	Text          pageText
}
