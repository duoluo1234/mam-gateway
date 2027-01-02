package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var rulesStatePath = flag.String("rules-state", "/etc/mihomo/rules-state.json", "managed rules state file path")
var mrsCatalogCachePath = flag.String("mrs-catalog", "/etc/mihomo/mrs-catalog-cache.json", "cached MetaCubeX MRS catalog path")

type RuleItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`             // "mrs_domain" | "mrs_ipcidr" | "yaml_classical" | "yaml_domain" | "yaml_ipcidr" | "custom"
	Format  string `json:"format,omitempty"` // "mrs" | "yaml" | "text" (auto-detected from URL if empty)
	Key     string `json:"key"`              // provider key for remote rulesets, or rule expr like "DOMAIN-SUFFIX,foo.com" for custom
	URL     string `json:"url"`              // remote ruleset url
	Target  string `json:"target"`           // outbound group / DIRECT / REJECT
	Enabled bool   `json:"enabled"`
	Pinned  bool   `json:"pinned,omitempty"`
	Desc    string `json:"desc"`
}

type RulesState struct {
	Items []RuleItem `json:"items"`
}

const (
	mrsDomainBase = "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/"
	mrsIPBase     = "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geoip/"
)

func presetRuleCatalog() []RuleItem {
	return []RuleItem{
		// L1: 私有/拦截
		{ID: "block-quic", Name: "🚫 禁用代理 QUIC (UDP/443)", Kind: "custom", Key: "AND,((DST-PORT,443),(NETWORK,udp),(NOT,((GEOIP,PRIVATE,no-resolve))),(NOT,((GEOIP,CN,no-resolve))))", Target: "REJECT", Enabled: true, Desc: "强制海外站点走 TCP（保留国内与局域网 HTTP/3 直连），消除跨境 UDP/QUIC 限速与断流"},
		{ID: "private-dom", Name: "🏠 私有域名直连 (Private)", Kind: "mrs_domain", Key: "mrs-private", URL: mrsDomainBase + "private.mrs", Target: "DIRECT", Enabled: true, Desc: "局域网 / .local / 路由器域名直连"},
		{ID: "ads", Name: "🚫 广告拦截", Kind: "mrs_domain", Key: "mrs-ads", URL: mrsDomainBase + "category-ads-all.mrs", Target: "REJECT", Enabled: false, Desc: "常见广告与追踪域名"},
		// L2: 游戏下载 / BT / 国内 AI 优先直连
		{ID: "games-cn", Name: "🎮 游戏平台国内直连", Kind: "mrs_domain", Key: "mrs-games-cn", URL: mrsDomainBase + "category-games@cn.mrs", Target: "DIRECT", Enabled: true, Desc: "Steam/Epic/暴雪/育碧国内直连"},
		{ID: "game-dl", Name: "⬇️ 游戏平台下载 CDN 直连", Kind: "mrs_domain", Key: "mrs-game-dl", URL: mrsDomainBase + "category-game-platforms-download.mrs", Target: "DIRECT", Enabled: true, Desc: "全游戏平台大文件下载直连"},
		{ID: "steam-cn", Name: "🎮 Steam 国内直连", Kind: "mrs_domain", Key: "mrs-steam-cn", URL: mrsDomainBase + "steam@cn.mrs", Target: "DIRECT", Enabled: true, Desc: "Steam 国内 CDN 直连"},
		{ID: "bt-tracker", Name: "🧲 BT Public Tracker 直连", Kind: "mrs_domain", Key: "mrs-tracker", URL: mrsDomainBase + "category-public-tracker.mrs", Target: "DIRECT", Enabled: true, Desc: "BT 下载 Tracker 不走代理"},
		{ID: "ai-cn", Name: "🤖 国内 AI 服务直连", Kind: "mrs_domain", Key: "mrs-ai-cn", URL: mrsDomainBase + "category-ai-cn.mrs", Target: "DIRECT", Enabled: true, Desc: "DeepSeek / Kimi / 豆包等国内 AI 直连"},
		{ID: "microsoft-cn", Name: "Ⓜ️ 微软国内直连 (Microsoft@CN)", Kind: "mrs_domain", Key: "mrs-microsoft-cn", URL: mrsDomainBase + "microsoft@cn.mrs", Target: "DIRECT", Enabled: false, Desc: "Windows Update / Office 国内 CDN 直连"},
		{ID: "apple-update", Name: "🍎 Apple 系统更新直连", Kind: "mrs_domain", Key: "mrs-apple-update", URL: mrsDomainBase + "apple-update.mrs", Target: "DIRECT", Enabled: false, Desc: "iOS / macOS 系统更新包直连加速"},
		// L2: AI 全家桶
		{ID: "openai", Name: "🤖 OpenAI / ChatGPT", Kind: "mrs_domain", Key: "mrs-openai", URL: mrsDomainBase + "openai.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "ChatGPT、OpenAI API"},
		{ID: "anthropic", Name: "🤖 Claude / Anthropic", Kind: "mrs_domain", Key: "mrs-anthropic", URL: mrsDomainBase + "anthropic.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Claude Web 与 API"},
		{ID: "gemini", Name: "✨ Google Gemini", Kind: "mrs_domain", Key: "mrs-gemini", URL: mrsDomainBase + "google-gemini.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Gemini 与 AI Studio"},
		{ID: "xai", Name: "🤖 Grok / xAI", Kind: "mrs_domain", Key: "mrs-xai", URL: mrsDomainBase + "xai.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "xAI / Grok"},
		{ID: "perplexity", Name: "🧠 Perplexity AI", Kind: "mrs_domain", Key: "mrs-perplexity", URL: mrsDomainBase + "perplexity.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Perplexity 独立 AI 规则"},
		{ID: "bing", Name: "🤖 Copilot / Bing", Kind: "mrs_domain", Key: "mrs-bing", URL: mrsDomainBase + "bing.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Bing 与 Microsoft Copilot"},
		{ID: "ai-other", Name: "🧠 AI 综合（非国内）", Kind: "mrs_domain", Key: "mrs-ai-noncn", URL: mrsDomainBase + "category-ai-!cn.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Perplexity、Cursor 等海外 AI"},
		// L2: 通讯与社交
		{ID: "zoom", Name: "📹 Zoom 视频会议", Kind: "mrs_domain", Key: "mrs-zoom", URL: mrsDomainBase + "zoom.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Zoom 会议"},
		{ID: "talkatone", Name: "📞 Talkatone", Kind: "mrs_domain", Key: "mrs-talkatone", URL: mrsDomainBase + "talkatone.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Talkatone 美区通话"},
		{ID: "telegram-dom", Name: "📨 Telegram 域名", Kind: "mrs_domain", Key: "mrs-telegram", URL: mrsDomainBase + "telegram.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Telegram 网页与域名"},
		{ID: "discord", Name: "🎧 Discord", Kind: "mrs_domain", Key: "mrs-discord", URL: mrsDomainBase + "discord.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Discord 语音与文字"},
		{ID: "communication", Name: "💬 即时通讯综合", Kind: "mrs_domain", Key: "mrs-comm", URL: mrsDomainBase + "category-communication.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "WhatsApp / LINE / Signal 等"},
		{ID: "whatsapp", Name: "💬 WhatsApp", Kind: "mrs_domain", Key: "mrs-whatsapp", URL: mrsDomainBase + "whatsapp.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "WhatsApp 即时通讯"},
		{ID: "line", Name: "💬 LINE", Kind: "mrs_domain", Key: "mrs-line", URL: mrsDomainBase + "line.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "LINE 即时通讯"},
		{ID: "twitter", Name: "🐦 Twitter / X", Kind: "mrs_domain", Key: "mrs-twitter", URL: mrsDomainBase + "twitter.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "X / Twitter 社交"},
		{ID: "instagram", Name: "📸 Instagram", Kind: "mrs_domain", Key: "mrs-instagram", URL: mrsDomainBase + "instagram.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Instagram 独立精细规则"},
		{ID: "facebook", Name: "📘 Facebook", Kind: "mrs_domain", Key: "mrs-facebook", URL: mrsDomainBase + "facebook.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Facebook / Meta 独立规则"},
		{ID: "tiktok", Name: "🎶 TikTok", Kind: "mrs_domain", Key: "mrs-tiktok", URL: mrsDomainBase + "tiktok.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "TikTok 海外版"},
		{ID: "social-noncn", Name: "🌐 海外社交媒体综合", Kind: "mrs_domain", Key: "mrs-social-noncn", URL: mrsDomainBase + "category-social-media-!cn.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Facebook / Instagram / Reddit / X 等"},
		{ID: "reddit", Name: "👽 Reddit", Kind: "mrs_domain", Key: "mrs-reddit", URL: mrsDomainBase + "reddit.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Reddit 社区"},
		// L2: 流媒体与影音
		{ID: "youtube", Name: "📹 YouTube", Kind: "mrs_domain", Key: "mrs-youtube", URL: mrsDomainBase + "youtube.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "YouTube 视频与播放资源"},
		{ID: "netflix", Name: "🎥 Netflix", Kind: "mrs_domain", Key: "mrs-netflix", URL: mrsDomainBase + "netflix.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Netflix 流媒体"},
		{ID: "disney", Name: "🎥 Disney+", Kind: "mrs_domain", Key: "mrs-disney", URL: mrsDomainBase + "disney.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Disney+ 流媒体"},
		{ID: "spotify", Name: "🎻 Spotify", Kind: "mrs_domain", Key: "mrs-spotify", URL: mrsDomainBase + "spotify.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Spotify 音乐"},
		{ID: "apple-tvplus", Name: "🎥 Apple TV+", Kind: "mrs_domain", Key: "mrs-apple-tvplus", URL: mrsDomainBase + "apple-tvplus.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Apple TV+ 流媒体"},
		{ID: "hbo", Name: "🎥 HBO / Max", Kind: "mrs_domain", Key: "mrs-hbo", URL: mrsDomainBase + "hbo.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "HBO / Max 流媒体"},
		{ID: "primevideo", Name: "🎥 Amazon Prime Video", Kind: "mrs_domain", Key: "mrs-primevideo", URL: mrsDomainBase + "primevideo.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "亚马逊流媒体"},
		{ID: "emby", Name: "🎬 Emby 海外服", Kind: "mrs_domain", Key: "mrs-emby", URL: mrsDomainBase + "category-emby.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "常见 Emby 公益/机场服"},
		{ID: "twitch", Name: "📺 Twitch", Kind: "mrs_domain", Key: "mrs-twitch", URL: mrsDomainBase + "twitch.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Twitch 直播"},
		{ID: "bahamut", Name: "📺 巴哈姆特动画疯", Kind: "mrs_domain", Key: "mrs-bahamut", URL: mrsDomainBase + "bahamut.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "台湾动画疯 / 巴哈姆特（仅限 TW）"},
		{ID: "kktv", Name: "📺 KKTV (台湾)", Kind: "mrs_domain", Key: "mrs-kktv", URL: mrsDomainBase + "kktv.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "台湾 KKTV（仅限 TW）"},
		{ID: "viu", Name: "📺 Viu (港台)", Kind: "mrs_domain", Key: "mrs-viu", URL: mrsDomainBase + "viu.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "香港/新加坡 Viu 流媒体"},
		{ID: "abema", Name: "📺 ABEMA (日本)", Kind: "mrs_domain", Key: "mrs-abema", URL: mrsDomainBase + "abema.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "日本 ABEMA 直播与点播（仅限 JP）"},
		{ID: "dmm", Name: "📺 DMM TV (日本)", Kind: "mrs_domain", Key: "mrs-dmm", URL: mrsDomainBase + "dmm.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "日本 DMM（仅限 JP）"},
		{ID: "bilibili", Name: "📺 Bilibili", Kind: "mrs_domain", Key: "mrs-bilibili", URL: mrsDomainBase + "bilibili.mrs", Target: "DIRECT", Enabled: false, Desc: "B站（可切港澳台解番剧）"},
		// L2: 开发 / 容器 / 学术 / 金融
		{ID: "github", Name: "🚀 GitHub", Kind: "mrs_domain", Key: "mrs-github", URL: mrsDomainBase + "github.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "GitHub 代码与 Release 下载"},
		{ID: "docker", Name: "📦 Docker", Kind: "mrs_domain", Key: "mrs-docker", URL: mrsDomainBase + "docker.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Docker Hub 镜像拉取"},
		{ID: "container", Name: "📦 容器服务综合", Kind: "mrs_domain", Key: "mrs-container", URL: mrsDomainBase + "category-container.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "ghcr / quay / gcr 等容器镜像"},
		{ID: "dev", Name: "💻 开发者服务综合", Kind: "mrs_domain", Key: "mrs-dev", URL: mrsDomainBase + "category-dev.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "npm / PyPI / Homebrew / StackOverflow 等"},
		{ID: "scholar", Name: "📚 学术科研 (Scholar)", Kind: "mrs_domain", Key: "mrs-scholar", URL: mrsDomainBase + "category-scholar-!cn.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "海外学术数据库与论文站点"},
		{ID: "speedtest", Name: "⚡ 测速工具 (Speedtest)", Kind: "mrs_domain", Key: "mrs-speedtest", URL: mrsDomainBase + "category-speedtest.mrs", Target: "DIRECT", Enabled: false, Desc: "Speedtest / Fast 等测速站点"},
		{ID: "paypal", Name: "💳 PayPal", Kind: "mrs_domain", Key: "mrs-paypal", URL: mrsDomainBase + "paypal.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "PayPal 支付"},
		{ID: "ecommerce", Name: "🛒 国外电商", Kind: "mrs_domain", Key: "mrs-ecommerce", URL: mrsDomainBase + "category-ecommerce.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Amazon / eBay / Shopify 等"},
		{ID: "crypto", Name: "🪙 加密货币", Kind: "mrs_domain", Key: "mrs-crypto", URL: mrsDomainBase + "category-cryptocurrency.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Binance / OKX / Coinbase 等"},
		{ID: "pt", Name: "⏬ PT 站点", Kind: "mrs_domain", Key: "mrs-pt", URL: mrsDomainBase + "category-pt.mrs", Target: "DIRECT", Enabled: false, Desc: "常见 PT 站点直连"},
		// L3: 综合生态（@cn 在全球前）
		{ID: "apple-cn", Name: "🍎 Apple 国内直连", Kind: "mrs_domain", Key: "mrs-apple-cn", URL: mrsDomainBase + "apple-cn.mrs", Target: "DIRECT", Enabled: true, Desc: "App Store / iCloud 国内 CDN 直连"},
		{ID: "apple-global", Name: "🍎 Apple 全球服务", Kind: "mrs_domain", Key: "mrs-apple", URL: mrsDomainBase + "apple.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Apple 全球服务（非国内 CDN）"},
		{ID: "icloud", Name: "☁️ iCloud", Kind: "mrs_domain", Key: "mrs-icloud", URL: mrsDomainBase + "icloud.mrs", Target: "DIRECT", Enabled: false, Desc: "iCloud 同步与云盘"},
		{ID: "onedrive", Name: "💾 OneDrive", Kind: "mrs_domain", Key: "mrs-onedrive", URL: mrsDomainBase + "onedrive.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "OneDrive 网盘"},
		{ID: "microsoft", Name: "Ⓜ️ Microsoft 服务", Kind: "mrs_domain", Key: "mrs-microsoft", URL: mrsDomainBase + "microsoft.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "微软服务与 Office"},
		{ID: "googlefcm", Name: "📢 Google FCM 推送", Kind: "mrs_domain", Key: "mrs-googlefcm", URL: mrsDomainBase + "googlefcm.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Android / Chrome 推送通知"},
		{ID: "google", Name: "🔍 Google 服务", Kind: "mrs_domain", Key: "mrs-google", URL: mrsDomainBase + "google.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Google 搜索、Drive、Play 等"},
		{ID: "cloudflare", Name: "☁️ Cloudflare", Kind: "mrs_domain", Key: "mrs-cloudflare", URL: mrsDomainBase + "cloudflare.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Cloudflare 控制台与服务"},
		{ID: "steam-global", Name: "🎮 Steam 商店/社区", Kind: "mrs_domain", Key: "mrs-steam", URL: mrsDomainBase + "steam.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "Steam 商店与社区（在 @cn 之后）"},
		{ID: "games-global", Name: "🎮 海外游戏平台综合", Kind: "mrs_domain", Key: "mrs-games", URL: mrsDomainBase + "category-games.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "PSN / Xbox / Nintendo / Epic 等"},
		{ID: "media-news", Name: "📰 海外新闻资讯", Kind: "mrs_domain", Key: "mrs-media", URL: mrsDomainBase + "category-media.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "国际新闻与媒体"},
		{ID: "entertainment", Name: "🌎 海外影音娱乐综合", Kind: "mrs_domain", Key: "mrs-entertainment", URL: mrsDomainBase + "category-entertainment.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "国际娱乐网站综合"},
		// L4: 区域/GFW 域名兜底
		{ID: "gfw", Name: "🧱 GFW 常见代理列表", Kind: "mrs_domain", Key: "mrs-gfw", URL: mrsDomainBase + "gfw.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "GFWList 代理域名集合"},
		{ID: "non-cn", Name: "🌍 海外域名兜底 (geolocation-!cn)", Kind: "mrs_domain", Key: "mrs-non-cn", URL: mrsDomainBase + "geolocation-!cn.mrs", Target: "🚀 默认代理", Enabled: true, Desc: "非中国大陆主流海外域名"},
		{ID: "cn-domain", Name: "🇨🇳 国内域名直连 (CN)", Kind: "mrs_domain", Key: "mrs-cn", URL: mrsDomainBase + "cn.mrs", Target: "DIRECT", Enabled: true, Desc: "中国大陆常见域名直连（baidu 等不走代理，默认开，可在规则页关闭）"},
		// L5: IP 规则（放所有域名之后，均自动 no-resolve）
		{ID: "private-ip", Name: "🏠 私有 IP 直连 (Private)", Kind: "mrs_ipcidr", Key: "mrs-private-ip", URL: mrsIPBase + "private.mrs", Target: "DIRECT", Enabled: true, Desc: "保留/局域网 IP 段直连"},
		{ID: "telegram-ip", Name: "📨 Telegram IP", Kind: "mrs_ipcidr", Key: "mrs-telegram-ip", URL: mrsIPBase + "telegram.mrs", Target: "🇭🇰 香港节点", Enabled: true, Desc: "Telegram 客户端直连 IP 段"},
		{ID: "twitter-ip", Name: "🐦 Twitter / X IP", Kind: "mrs_ipcidr", Key: "mrs-twitter-ip", URL: mrsIPBase + "twitter.mrs", Target: "🇭🇰 香港节点", Enabled: false, Desc: "Twitter / X IP 段"},
		{ID: "facebook-ip", Name: "🌐 Facebook IP", Kind: "mrs_ipcidr", Key: "mrs-facebook-ip", URL: mrsIPBase + "facebook.mrs", Target: "🇭🇰 香港节点", Enabled: false, Desc: "Meta / Facebook IP 段"},
		{ID: "google-ip", Name: "🔍 Google IP", Kind: "mrs_ipcidr", Key: "mrs-google-ip", URL: mrsIPBase + "google.mrs", Target: "🚀 默认代理", Enabled: false, Desc: "Google IP 段"},
		{ID: "netflix-ip", Name: "🎥 Netflix IP", Kind: "mrs_ipcidr", Key: "mrs-netflix-ip", URL: mrsIPBase + "netflix.mrs", Target: "🇯🇵 日本节点", Enabled: false, Desc: "Netflix IP 段"},
		{ID: "cloudflare-ip", Name: "☁️ Cloudflare CDN IP", Kind: "mrs_ipcidr", Key: "mrs-cloudflare-ip", URL: mrsIPBase + "cloudflare.mrs", Target: "🇯🇵 日本节点", Enabled: false, Desc: "Cloudflare CDN 全量 IP 段"},
		{ID: "cn-ip", Name: "🇨🇳 国内 IP 直连 (CN)", Kind: "mrs_ipcidr", Key: "mrs-cn-ip", URL: mrsIPBase + "cn.mrs", Target: "DIRECT", Enabled: true, Desc: "中国大陆 IP 段直连（不解析域名）"},
	}
}

func defaultRulesState() RulesState {
	var items []RuleItem
	for _, it := range presetRuleCatalog() {
		if it.Enabled {
			items = append(items, it)
		}
	}
	return RulesState{Items: items}
}

var rulesMu sync.Mutex

func repairKnownGhostRules(items []RuleItem) ([]RuleItem, bool) {
	changed := false
	for i := range items {
		k := strings.TrimSpace(items[i].Key)
		switch k {
		case "mrs-cloudflare":
			if strings.TrimSpace(items[i].ID) == "" {
				items[i].ID = "cloudflare"
				changed = true
			}
			if strings.TrimSpace(items[i].Kind) == "" {
				items[i].Kind = "mrs_domain"
				changed = true
			}
			if strings.TrimSpace(items[i].URL) == "" {
				items[i].URL = mrsDomainBase + "cloudflare.mrs"
				changed = true
			}
		case "mrs-cloudflare-ip":
			if strings.TrimSpace(items[i].ID) == "" {
				items[i].ID = "cloudflare-ip"
				changed = true
			}
			if strings.TrimSpace(items[i].Kind) == "" {
				items[i].Kind = "mrs_ipcidr"
				changed = true
			}
			if strings.TrimSpace(items[i].URL) == "" {
				items[i].URL = mrsIPBase + "cloudflare.mrs"
				changed = true
			}
		}
	}
	return items, changed
}

func loadRulesState() RulesState {
	rulesMu.Lock()
	defer rulesMu.Unlock()
	b, err := os.ReadFile(*rulesStatePath)
	if err != nil {
		if os.IsNotExist(err) {
			// 仅全新安装（文件不存在）才播种默认规则并落盘
			st := defaultRulesState()
			_ = saveRulesStateFile(st)
			return st
		}
		// 读失败（权限/IO）不复活默认：返回空，绝不把默认 32 条写回覆盖用户状态
		return RulesState{Items: []RuleItem{}}
	}
	var st RulesState
	if jerr := json.Unmarshal(b, &st); jerr != nil {
		// 文件已存在但 JSON 损坏/为空/为 [] 等非对象：仅在 .corrupt 不存在时保留原件备份，
		// 内存返回空列表且不落盘——旧行为返回默认 32 条，后续任何保存都会把默认写回，
		// 用户清空/损坏前的真实状态被静默复活覆盖。
		corruptPath := *rulesStatePath + ".corrupt"
		if _, statErr := os.Stat(corruptPath); os.IsNotExist(statErr) {
			_ = os.WriteFile(corruptPath, b, 0o600)
		}
		return RulesState{Items: []RuleItem{}}
	}
	// 用户主动清空全部规则时（Items 为空数组），保持空列表不再强行复活 32 条默认规则
	if len(st.Items) == 0 {
		if st.Items == nil {
			st.Items = []RuleItem{}
		}
		return st
	}
	dirty := false
	if repaired, ok := repairKnownGhostRules(st.Items); ok {
		st.Items = repaired
		dirty = true
	}
	hasQuic := false
	for i := range st.Items {
		if st.Items[i].ID == "block-quic" || (strings.Contains(st.Items[i].Key, "DST-PORT,443") && strings.Contains(strings.ToLower(st.Items[i].Key), "udp")) {
			hasQuic = true
			// Migrate legacy global UDP/443 REJECT to foreign-only (exclude GEOIP,CN)
			if st.Items[i].Key == "AND,((DST-PORT,443),(NETWORK,udp))" {
				st.Items[i].Key = "AND,((DST-PORT,443),(NETWORK,udp),(NOT,((GEOIP,CN))))"
				st.Items[i].Desc = "强制海外站点走 TCP（保留国内 HTTP/3 直连），消除跨境 UDP/QUIC 限速与断流"
				dirty = true
			}
			break
		}
	}
	if !hasQuic {
		quicItem := RuleItem{
			ID: "block-quic", Name: "🚫 禁用代理 QUIC (UDP/443)", Kind: "custom",
			Key: "AND,((DST-PORT,443),(NETWORK,udp),(NOT,((GEOIP,PRIVATE,no-resolve))),(NOT,((GEOIP,CN,no-resolve))))", Target: "REJECT", Enabled: true,
			Desc: "强制海外站点走 TCP（保留国内与局域网 HTTP/3 直连），消除跨境 UDP/QUIC 限速与断流",
		}
		st.Items = append([]RuleItem{quicItem}, st.Items...)
		dirty = true
	}
	// 国内域名直连默认开：旧状态里完全没有 cn-domain 时补入并启用
	// 用户已显式
	// 保留该条目（哪怕关闭）时尊重其选择，不强行复活。
	hasCNDomain := false
	for i := range st.Items {
		if st.Items[i].ID == "cn-domain" || sanitizeKey(st.Items[i].Key) == "mrs-cn" {
			hasCNDomain = true
			break
		}
	}
	if !hasCNDomain {
		cnItem := RuleItem{
			ID: "cn-domain", Name: "🇨🇳 国内域名直连 (CN)", Kind: "mrs_domain",
			Key: "mrs-cn", URL: mrsDomainBase + "cn.mrs", Target: "DIRECT", Enabled: true,
			Desc: "中国大陆常见域名直连（baidu 等不走代理，默认开，可在规则页关闭）",
		}
		insertAt := len(st.Items)
		for i := range st.Items {
			k := sanitizeKey(st.Items[i].Key)
			if k == "mrs-gfw" || k == "mrs-non-cn" || st.Items[i].Kind == "mrs_ipcidr" || st.Items[i].Kind == "yaml_ipcidr" {
				insertAt = i
				break
			}
		}
		st.Items = append(st.Items, RuleItem{})
		copy(st.Items[insertAt+1:], st.Items[insertAt:])
		st.Items[insertAt] = cnItem
		dirty = true
	}
	if dirty {
		_ = saveRulesStateFile(st)
	}
	return st
}

func saveRulesStateFile(st RulesState) error {
	if err := os.MkdirAll(filepath.Dir(*rulesStatePath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(*rulesStatePath, b, 0o600)
}

func isRemoteRuleKind(kind string) bool {
	switch kind {
	case "mrs_domain", "mrs_ipcidr", "yaml_classical", "yaml_domain", "yaml_ipcidr":
		return true
	}
	return false
}

func resolveRuleProviderSpec(it RuleItem) (format, behavior, ext string) {
	u := strings.ToLower(strings.TrimSpace(it.URL))
	format = strings.ToLower(strings.TrimSpace(it.Format))
	if format != "mrs" && format != "yaml" && format != "text" {
		switch {
		case strings.HasSuffix(u, ".mrs"):
			format = "mrs"
		case strings.HasSuffix(u, ".list") || strings.HasSuffix(u, ".txt"):
			format = "text"
		case strings.HasSuffix(u, ".yaml") || strings.HasSuffix(u, ".yml"):
			format = "yaml"
		case strings.HasPrefix(it.Kind, "mrs_"):
			format = "mrs"
		default:
			format = "yaml"
		}
	}
	switch it.Kind {
	case "mrs_ipcidr", "yaml_ipcidr":
		behavior = "ipcidr"
	case "yaml_classical":
		behavior = "classical"
	default:
		behavior = "domain"
	}
	switch format {
	case "mrs":
		ext = "mrs"
	case "text":
		ext = "list"
	default:
		ext = "yaml"
	}
	return
}

// ruleLayerRank 与前端 ruleLayerInfo 保持 100% 一致的 L1→L5 分层权重，
// 用于内核切换或自动归位时做稳定排序（同层保持用户手工相对顺序）。
func ruleLayerRank(it RuleItem) int {
	key := strings.ToLower(strings.TrimSpace(it.Key))
	k := strings.ToLower(strings.TrimSpace(it.Key + " " + it.Name + " " + it.URL))
	if it.Kind == "mrs_ipcidr" || it.Kind == "yaml_ipcidr" {
		if key == "mrs-private-ip" || strings.Contains(k, "private") {
			return 50
		}
		if key == "mrs-cn-ip" || strings.Contains(k, "/geoip/cn.") {
			return 60
		}
		return 54
	}
	if it.Target == "REJECT" || key == "mrs-ads" || strings.Contains(k, "block-quic") {
		return 5
	}
	if key == "mrs-private" || strings.Contains(k, "private") {
		return 8
	}
	if it.Kind == "custom" {
		return 12
	}
	if key == "mrs-gfw" {
		return 42
	}
	if key == "mrs-non-cn" || strings.Contains(k, "geolocation-!cn") {
		return 44
	}
	if key == "mrs-cn" || strings.Contains(k, "/geosite/cn.") {
		// 国内直连必须排在 gfw/non-cn 海外兜底之前，否则 baidu 等
		// 国内域名可能先被海外兜底规则卷走。
		return 40
	}
	if strings.Contains(key, "@cn") || strings.HasSuffix(key, "-cn") ||
		strings.Contains(key, "game-dl") || strings.Contains(key, "tracker") ||
		strings.Contains(key, "mrs-pt") || strings.Contains(key, "apple-update") ||
		strings.Contains(key, "ai-cn") || strings.Contains(key, "bilibili") ||
		(it.Target == "DIRECT" && (strings.Contains(k, "国内") || strings.Contains(k, "直连") || strings.Contains(k, "下载") || strings.Contains(k, "pt") || strings.Contains(k, "tracker"))) {
		return 16
	}
	switch key {
	case "mrs-ai-noncn", "mrs-social-noncn", "mrs-dev", "mrs-google", "mrs-apple", "mrs-microsoft", "mrs-steam", "mrs-games", "mrs-entertainment", "mrs-comm":
		return 32
	}
	return 22
}

// enforcePinnedRuleOrder 将所有置顶规则稳定保持在列表最上方，不改变置顶区与普通区各自的相对顺序。
func enforcePinnedRuleOrder(items []RuleItem) []RuleItem {
	if len(items) <= 1 {
		return items
	}
	pinned := make([]RuleItem, 0, len(items))
	normal := make([]RuleItem, 0, len(items))
	for _, it := range items {
		if it.Pinned {
			pinned = append(pinned, it)
		} else {
			normal = append(normal, it)
		}
	}
	if len(pinned) == 0 || len(normal) == 0 {
		return items
	}
	return append(pinned, normal...)
}

// normalizeRulesStateOrder 按 L1→L5 拓扑权重做稳定排序（置顶规则始终锁定最上方，同层保持原顺序），返回是否发生了顺序调整。
func normalizeRulesStateOrder(st *RulesState) bool {
	if st == nil || len(st.Items) <= 1 {
		return false
	}
	before := make([]string, len(st.Items))
	for i, it := range st.Items {
		before[i] = it.ID + "|" + it.Key
	}
	sort.SliceStable(st.Items, func(i, j int) bool {
		if st.Items[i].Pinned != st.Items[j].Pinned {
			return st.Items[i].Pinned
		}
		if st.Items[i].Pinned {
			return false
		}
		return ruleLayerRank(st.Items[i]) < ruleLayerRank(st.Items[j])
	})
	for i, it := range st.Items {
		if before[i] != it.ID+"|"+it.Key {
			return true
		}
	}
	return false
}

// ensureNormalizedRulesStateOrder 在内核切换前自动修复跨层乱序（如 IP 规则误排在域名兜底前），
// 保证切换后 Mihomo / sing-box 均以干净的 L1→L5 拓扑运行，无需手动点击修复排序。
func ensureNormalizedRulesStateOrder() bool {
	st := loadRulesState()
	if !normalizeRulesStateOrder(&st) {
		return false
	}
	_ = saveRulesStateFile(st)
	if mihomoCfgPath != nil && strings.TrimSpace(*mihomoCfgPath) != "" {
		if raw, err := os.ReadFile(*mihomoCfgPath); err == nil && len(raw) > 0 {
			if nextCfg, err := replaceRulesSectionInConfig(string(raw), st); err == nil && nextCfg != string(raw) {
				_ = atomicWriteFile(*mihomoCfgPath, []byte(nextCfg), 0o600)
			}
		}
	}
	return true
}

// coreGroupTargets 是规则生成时实际可用的核心出口：
// 用户删/改名 🚀 默认代理 / 🐟 漏网之鱼 后，生成器不得再硬编码引用不存在的组
// （悬空引用会让 Mihomo reload 整体拒绝），必须回退到现存组/静态节点/DIRECT。
type coreGroupTargets struct {
	Default string // 规则集拉取与 custom-proxy 的出口
	Final   string // MATCH 兜底出口
}

func resolveCoreGroupTargets(cfgText string) coreGroupTargets {
	groups := collectSectionItemNames(cfgText, "proxy-groups")
	statics := collectSectionItemNames(cfgText, "proxies")
	has := func(n string) bool {
		for _, g := range groups {
			if g == n {
				return true
			}
		}
		return false
	}
	first := "DIRECT"
	if len(groups) > 0 {
		first = groups[0]
	} else if len(statics) > 0 {
		first = statics[0]
	}
	def := first
	if has("🚀 默认代理") {
		def = "🚀 默认代理"
	} else if has("🐟 漏网之鱼") {
		def = "🐟 漏网之鱼"
	}
	fin := first
	if has("🐟 漏网之鱼") {
		fin = "🐟 漏网之鱼"
	} else if has("🚀 默认代理") {
		fin = "🚀 默认代理"
	}
	return coreGroupTargets{Default: def, Final: fin}
}

func buildRulesSectionYAML(st RulesState) string {
	// 无配置上下文时（仅测试/独立生成）沿用默认组名；真实保存路径走
	// replaceRulesSectionInConfig，按现存组解析回退。
	return buildRulesSectionYAMLWithPinned(st, nil, coreGroupTargets{Default: "🚀 默认代理", Final: "🐟 漏网之鱼"})
}

func buildRulesSectionYAMLWithPinned(st RulesState, pinnedTargets map[string]string, targets coreGroupTargets) string {
	if targets.Default == "" {
		targets.Default = "DIRECT"
	}
	if targets.Final == "" {
		targets.Final = targets.Default
	}
	var rp strings.Builder
	rp.WriteString("rule-providers:\n")
	rp.WriteString("  custom-direct:\n")
	rp.WriteString("    type: file\n")
	rp.WriteString("    behavior: domain\n")
	rp.WriteString("    path: ./rules/custom-direct.yaml\n")
	rp.WriteString("  custom-proxy:\n")
	rp.WriteString("    type: file\n")
	rp.WriteString("    behavior: domain\n")
	rp.WriteString("    path: ./rules/custom-proxy.yaml\n")
	rp.WriteString("  cf-auto-direct:\n")
	rp.WriteString("    type: file\n")
	rp.WriteString("    behavior: domain\n")
	rp.WriteString("    path: ./rules/cf-auto-direct.yaml\n")
	if customDir != nil && strings.TrimSpace(*customDir) != "" {
		cfAutoPath := filepath.Join(*customDir, "cf-auto-direct.yaml")
		if _, err := os.Stat(cfAutoPath); os.IsNotExist(err) {
			_ = os.MkdirAll(*customDir, 0o755)
			_ = atomicWriteFile(cfAutoPath, []byte("payload: []\n"), 0o600)
		}
	}

	seenKeys := map[string]bool{"custom-direct": true, "custom-proxy": true, "cf-auto-direct": true}
	for _, it := range st.Items {
		if !it.Enabled || !isRemoteRuleKind(it.Kind) {
			continue
		}
		key := sanitizeKey(it.Key)
		if key == "" || seenKeys[key] || strings.TrimSpace(it.URL) == "" {
			continue
		}
		seenKeys[key] = true
		format, beh, ext := resolveRuleProviderSpec(it)
		rp.WriteString(fmt.Sprintf("  %s:\n", key))
		rp.WriteString("    type: http\n")
		rp.WriteString(fmt.Sprintf("    format: %s\n", format))
		rp.WriteString(fmt.Sprintf("    behavior: %s\n", beh))
		if targets.Default != "DIRECT" {
			rp.WriteString(fmt.Sprintf("    proxy: %q\n", targets.Default))
		}
		rp.WriteString(fmt.Sprintf("    url: %q\n", strings.TrimSpace(it.URL)))
		rp.WriteString(fmt.Sprintf("    path: ./ruleset/%s.%s\n", key, ext))
		rp.WriteString("    interval: 86400\n")
	}

	var rl strings.Builder
	rl.WriteString("\nrules:\n")
	rl.WriteString("  - IP-CIDR,223.5.5.5/32,DIRECT,no-resolve\n")
	rl.WriteString("  - IP-CIDR,223.6.6.6/32,DIRECT,no-resolve\n")
	rl.WriteString("  - IP-CIDR,1.12.12.12/32,DIRECT,no-resolve\n")
	rl.WriteString("  - IP-CIDR,119.29.29.29/32,DIRECT,no-resolve\n")
	rl.WriteString("  - RULE-SET,custom-direct,DIRECT\n")
	rl.WriteString(fmt.Sprintf("  - %q\n", "RULE-SET,custom-proxy,"+targets.Default))
	// 分层注入 cf-auto-direct：必须排在 AI / TG / 流媒体 / GFW 等明确代理规则组之后，
	// 但在 mrs-cloudflare / mrs-non-cn / IP 兜底规则之前，避免把被墙或锁区 CF 站强拉直连。
	cfAutoInserted := false
	insertCFAuto := func() {
		if !cfAutoInserted {
			rl.WriteString("  - RULE-SET,cf-auto-direct,DIRECT\n")
			cfAutoInserted = true
		}
	}
	hasGFWRule := false
	for _, it := range st.Items {
		if it.Enabled && sanitizeKey(it.Key) == "mrs-gfw" {
			hasGFWRule = true
			break
		}
	}
	for _, it := range st.Items {
		if !it.Enabled || strings.TrimSpace(it.Target) == "" {
			continue
		}
		key := sanitizeKey(it.Key)
		if !cfAutoInserted && !hasGFWRule {
			if key == "mrs-cloudflare" || key == "mrs-non-cn" ||
				it.Kind == "mrs_ipcidr" || it.Kind == "yaml_ipcidr" {
				insertCFAuto()
			}
		}
		tgt := it.Target
		if mapped, ok := pinnedTargets[tgt]; ok {
			tgt = mapped
		}
		switch it.Kind {
		case "mrs_domain", "yaml_domain", "yaml_classical":
			if key != "" && seenKeys[key] {
				rl.WriteString(fmt.Sprintf("  - %q\n", fmt.Sprintf("RULE-SET,%s,%s", key, tgt)))
			}
		case "mrs_ipcidr", "yaml_ipcidr":
			if key != "" && seenKeys[key] {
				rl.WriteString(fmt.Sprintf("  - %q\n", fmt.Sprintf("RULE-SET,%s,%s,no-resolve", key, tgt)))
			}
		case "custom":
			expr := strings.TrimSpace(it.Key)
			if expr != "" {
				// Normalize IN-NAME,<alias> to Mihomo's actual listener name (sanitizeKey(it.ID))
				// so rules using home-<id> or display name behave identically across Mihomo and sing-box.
				if parts := strings.SplitN(expr, ",", 2); len(parts) == 2 && strings.EqualFold(strings.TrimSpace(parts[0]), "IN-NAME") {
					rawVal := strings.TrimSpace(parts[1])
					normVal := strings.TrimPrefix(rawVal, "home-")
					for _, cib := range loadInboundsState().Items {
						sk := sanitizeKey(cib.ID)
						if strings.EqualFold(normVal, sk) || strings.EqualFold(normVal, cib.ID) || strings.EqualFold(rawVal, cib.Name) {
							expr = "IN-NAME," + sk
							break
						}
					}
				}
				// e.g. "DOMAIN-SUFFIX,example.com" or "IP-CIDR,1.2.3.4/32"
				if strings.HasPrefix(strings.ToUpper(expr), "IP-CIDR") && !strings.Contains(expr, "no-resolve") {
					rl.WriteString(fmt.Sprintf("  - %q\n", fmt.Sprintf("%s,%s,no-resolve", expr, tgt)))
				} else {
					rl.WriteString(fmt.Sprintf("  - %q\n", fmt.Sprintf("%s,%s", expr, tgt)))
				}
			}
		}
		if hasGFWRule && key == "mrs-gfw" {
			insertCFAuto()
		}
	}
	insertCFAuto()
	rl.WriteString("  - IP-CIDR,192.168.0.0/16,DIRECT,no-resolve\n")
	rl.WriteString("  - IP-CIDR,10.0.0.0/8,DIRECT,no-resolve\n")
	rl.WriteString("  - IP-CIDR,172.16.0.0/12,DIRECT,no-resolve\n")
	rl.WriteString(fmt.Sprintf("  - %q\n", "MATCH,"+targets.Final))
	return rp.String() + rl.String()
}

const (
	pinnedBlockStart = "  # --- LDM_PINNED_NODES_START ---"
	pinnedBlockEnd   = "  # --- LDM_PINNED_NODES_END ---"
)

func syncPinnedNodeGroups(cfgText string, st RulesState) (string, map[string]string) {
	// Strip previous managed pinned-node groups first
	if sIdx := strings.Index(cfgText, pinnedBlockStart); sIdx >= 0 {
		if eIdx := strings.Index(cfgText[sIdx:], pinnedBlockEnd); eIdx >= 0 {
			endPos := sIdx + eIdx + len(pinnedBlockEnd)
			if endPos < len(cfgText) && cfgText[endPos] == '\n' {
				endPos++
			}
			cfgText = cfgText[:sIdx] + cfgText[endPos:]
		}
	}

	// 已知出口 = 内置 + 现存组 + 静态节点（block/flow/引号键/name 非首键均识别，
	// 否则会把现存组误判为节点名再生成 🎯 虚拟组，或反之漏判悬空引用）
	known := map[string]bool{
		"DIRECT": true, "REJECT": true, "REJECT-DROP": true, "PASS": true, "COMPATIBLE": true,
	}
	for _, n := range collectSectionItemNames(cfgText, "proxy-groups") {
		known[n] = true
	}
	for _, n := range collectSectionItemNames(cfgText, "proxies") {
		known[n] = true
	}

	provNames := extractProviderNamesAll(cfgText)
	sort.Strings(provNames)

	fallbackTarget := resolveCoreGroupTargets(cfgText).Default

	pinnedMap := map[string]string{}
	var pinnedOrder []string
	for _, it := range st.Items {
		if !it.Enabled {
			continue
		}
		t := strings.TrimSpace(it.Target)
		if t == "" || known[t] {
			continue
		}
		if _, exists := pinnedMap[t]; !exists {
			// 核心组/地区组名是组名而非节点名：组被删/改名后回退现存出口，
			// 不得生成 🎯 虚拟组去匹配同名节点（几乎必然匹配不到且掩盖悬空引用）
			isGroupName := protectedGroups[t]
			if !isGroupName {
				for _, spec := range globalRegionSpecs {
					if spec.Name == t {
						isGroupName = true
						break
					}
				}
			}
			if isGroupName || len(provNames) == 0 {
				// 无订阅或目标为已删组名时，不可生成悬空 🎯 虚拟组，安全降级到现存核心组/DIRECT
				pinnedMap[t] = fallbackTarget
			} else {
				pinnedMap[t] = "🎯 " + t
				pinnedOrder = append(pinnedOrder, t)
			}
		}
	}
	if len(pinnedOrder) == 0 || len(provNames) == 0 {
		return cfgText, pinnedMap
	}

	var blk strings.Builder
	blk.WriteString(pinnedBlockStart + "\n")
	for _, node := range pinnedOrder {
		gName := pinnedMap[node]
		blk.WriteString(fmt.Sprintf("  - name: %q\n", gName))
		blk.WriteString("    type: select\n")
		blk.WriteString("    hidden: true\n")
		blk.WriteString("    use: " + quoteYAMLList(provNames) + "\n")
		blk.WriteString(fmt.Sprintf("    filter: %q\n", "^"+regexp.QuoteMeta(node)+"$"))
	}
	blk.WriteString(pinnedBlockEnd + "\n")

	// 插入点：🐟 漏网之鱼 之前；无此组时插到 proxy-groups 段尾（段外插入会生成非法结构）
	anchor := "  - name: \"🐟 漏网之鱼\""
	if idx := strings.Index(cfgText, anchor); idx >= 0 {
		cfgText = cfgText[:idx] + blk.String() + cfgText[idx:]
	} else if lines := strings.Split(cfgText, "\n"); true {
		if gs, ge, _ := topLevelSectionRange(lines, "proxy-groups"); gs >= 0 {
			out := append([]string{}, lines[:ge]...)
			out = append(out, strings.Split(strings.TrimSuffix(blk.String(), "\n"), "\n")...)
			out = append(out, lines[ge:]...)
			cfgText = strings.Join(out, "\n")
		}
	}
	return cfgText, pinnedMap
}

func extractManagedBlock(text, beginMark, endMark string) string {
	bIdx := strings.Index(text, beginMark)
	if bIdx < 0 {
		return ""
	}
	eIdx := strings.Index(text[bIdx:], endMark)
	if eIdx < 0 {
		return ""
	}
	endPos := bIdx + eIdx + len(endMark)
	if endPos < len(text) && text[endPos] == '\n' {
		endPos++
	}
	return text[bIdx:endPos]
}

// extractTrailingTopLevelSectionsAfterRules 按顶层 YAML 块过滤保留 rule-providers:/rules: 之后
// （含夹在 rule-providers 与 rules 之间）的所有手写顶层段（如 tunnels:/listeners:/sniffer: 等），
// 跳过 rule-providers 与 rules 本身，彻底避免生成重复 rules: 键或截断自定义段。
// 引号键（"rules":）与 flow 段同样识别；段前注释随保留段一起保留，
// 被跳过段的注释随段丢弃，文末游离注释保留。
func extractTrailingTopLevelSectionsAfterRules(section string) string {
	lines := strings.Split(strings.ReplaceAll(section, "\r\n", "\n"), "\n")
	var kept []string
	var pending []string // 尚未归属的注释/空行，归下一段所有
	skipCurrent := true
	seenSection := false
	for _, ln := range lines {
		trim := strings.TrimSpace(ln)
		if trim == "" || strings.HasPrefix(trim, "#") {
			pending = append(pending, ln)
			continue
		}
		if key, _, ok := topLevelYAMLKey(ln); ok {
			seenSection = true
			skipCurrent = (key == "rule-providers" || key == "rules")
			if !skipCurrent {
				kept = append(kept, pending...)
				kept = append(kept, ln)
			}
			pending = nil
			continue
		}
		if !seenSection {
			// 段首之前的游离内容（不应出现）直接丢弃，避免生成非法顶层行
			pending = nil
			continue
		}
		if !skipCurrent {
			kept = append(kept, pending...)
			kept = append(kept, ln)
		}
		pending = nil
	}
	// 文末注释保留（哪怕最后一段被跳过，注释本身无害且可能是用户备忘）
	for _, ln := range pending {
		if strings.HasPrefix(strings.TrimSpace(ln), "#") {
			kept = append(kept, ln)
		}
	}
	trimmed := strings.Trim(strings.Join(kept, "\n"), "\n")
	if trimmed == "" {
		return ""
	}
	return "\n" + trimmed + "\n"
}

func replaceRulesSectionInConfig(cfgText string, st RulesState) (string, error) {
	// Preserve managed client-policy (device groups / kids block) and Real-IP QUIC blocks across rules rebuild
	clientPolBlk := extractManagedBlock(cfgText, clientPolicyBeginMark, clientPolicyEndMark)
	quicBlk := extractManagedBlock(cfgText, quicBlockBeginMark, quicBlockEndMark)

	cfgText, pinnedMap := syncPinnedNodeGroups(cfgText, st)
	targets := resolveCoreGroupTargets(cfgText)
	// 定位第一个顶层 rule-providers:/rules:（引号键/flow 均可），其后全部重建，
	// 其它手写顶层段由 extractTrailing 保留——字面锚点 "\nrule-providers:" 会漏掉
	// 引号键写法，导致旧段残留生成重复 rules: 键。
	lines := strings.Split(strings.ReplaceAll(cfgText, "\r\n", "\n"), "\n")
	cut := -1
	for i, ln := range lines {
		if key, _, ok := topLevelYAMLKey(ln); ok && (key == "rule-providers" || key == "rules") {
			cut = i
			break
		}
	}
	var head, trailing string
	if cut < 0 {
		head = strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n\n"
	} else {
		head = strings.Join(lines[:cut], "\n")
		if head != "" {
			head += "\n"
		}
		trailing = extractTrailingTopLevelSectionsAfterRules(strings.Join(lines[cut:], "\n"))
	}
	out := head + buildRulesSectionYAMLWithPinned(st, pinnedMap, targets) + trailing
	if clientPolBlk != "" || quicBlk != "" {
		if rIdx := strings.Index(out, "\nrules:\n"); rIdx >= 0 {
			ins := rIdx + len("\nrules:\n")
			out = out[:ins] + clientPolBlk + quicBlk + out[ins:]
		}
	}
	lastAppliedGroupMapMu.Lock()
	lastAppliedGroupInited = false
	lastAppliedGroupMapMu.Unlock()
	return syncCoreSelectorGroups(out), nil
}

// syncCoreSelectorGroups keeps "🚀 默认代理" and "🐟 漏网之鱼" member lists aligned
// with all defined region/business proxy groups, static nodes (e.g. ECMP), DIRECT,
// and all configured proxy-providers (via `use:`) so single nodes can be selected directly.
// 核心组缺失时不生成对它的引用（🐟 成员不再硬塞不存在的 🚀）；
// block / flow 条目 / 整段 flow / 引号键写法均同步，且不产生重复 proxies:/use: 键。
func syncCoreSelectorGroups(cfgText string) string {
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	gs, ge, rest := topLevelSectionRange(lines, "proxy-groups")
	if gs < 0 {
		return cfgText
	}

	var allGroups []string
	groupSet := map[string]bool{}
	for _, n := range collectSectionItemNames(cfgText, "proxy-groups") {
		groupSet[n] = true
		if n != "🚀 默认代理" && n != "🐟 漏网之鱼" && !strings.HasPrefix(n, "🎯 ") {
			allGroups = append(allGroups, n)
		}
	}
	staticNodes := collectSectionItemNames(cfgText, "proxies")
	provNames := extractProviderNamesAll(cfgText)
	sort.Strings(provNames)

	dedupe := func(in []string) []string {
		seen := map[string]bool{}
		var out []string
		for _, x := range in {
			if x != "" && !seen[x] {
				seen[x] = true
				out = append(out, x)
			}
		}
		return out
	}
	defaultMembers := dedupe(append(append(append([]string{}, allGroups...), staticNodes...), "DIRECT"))
	finalMembers := defaultMembers
	if groupSet["🚀 默认代理"] {
		finalMembers = dedupe(append([]string{"🚀 默认代理"}, defaultMembers...))
	}
	membersFor := func(name string) []string {
		if name == "🐟 漏网之鱼" {
			return finalMembers
		}
		return defaultMembers
	}
	isCore := func(name string) bool {
		return name == "🚀 默认代理" || name == "🐟 漏网之鱼"
	}

	// 整段 flow：proxy-groups: [{...}, {...}]（可跨行）→ 转 block 条目逐个改写核心组，
	// 其余组 flow 原文保留，避免整段不同步或生成重复键。
	if strings.HasPrefix(strings.TrimSpace(rest), "[") {
		joined, flowEnd := flowSectionText(lines, gs, ge, rest)
		inner, bracket, ok := flowInner(joined)
		if !ok || bracket != '[' {
			return cfgText
		}
		var out []string
		out = append(out, lines[:gs]...)
		out = append(out, "proxy-groups:")
		for _, item := range splitYAMLFlowItems(inner) {
			out = append(out, "  - "+rewriteFlowGroupItem(item, isCore, membersFor, provNames))
		}
		out = append(out, lines[flowEnd:ge]...)
		out = append(out, lines[ge:]...)
		return strings.Join(out, "\n")
	}

	childInd := sectionChildIndent(lines, gs, ge)
	if childInd < 0 {
		return cfgText
	}
	// 按条目切分 section：条目行 = childInd 缩进的 "- ..."
	var starts []int
	for i := gs + 1; i < ge; i++ {
		trim := strings.TrimSpace(lines[i])
		if yamlLineIndent(lines[i]) == childInd && (strings.HasPrefix(trim, "- ") || trim == "-") {
			starts = append(starts, i)
		}
	}
	if len(starts) == 0 {
		return cfgText
	}
	var out []string
	out = append(out, lines[:starts[0]]...)
	for k, st := range starts {
		en := ge
		if k+1 < len(starts) {
			en = starts[k+1]
		}
		chunk := lines[st:en]
		out = append(out, rewriteCoreGroupChunk(chunk, childInd, isCore, membersFor, provNames)...)
	}
	out = append(out, lines[ge:]...)
	return strings.Join(out, "\n")
}

// rewriteFlowGroupItem 改写 flow 写法策略组条目 {name: ..., proxies: [...], use: [...]}
// 的核心组成员；非核心组原文返回。重复 proxies/use 键只保留一份新值。
func rewriteFlowGroupItem(item string, isCore func(string) bool, membersFor func(string) []string, provNames []string) string {
	inner, bracket, ok := flowInner(item)
	if !ok || bracket != '{' {
		return item
	}
	entries := flowMapEntries(inner)
	name := ""
	for _, e := range entries {
		if e[0] == "name" {
			name = unquoteYAMLScalar(e[1])
			break
		}
	}
	if !isCore(name) {
		return item
	}
	var parts []string
	inserted := false
	for _, e := range entries {
		if e[0] == "proxies" || e[0] == "use" {
			if !inserted {
				parts = append(parts, "proxies: "+quoteYAMLList(membersFor(name)))
				if len(provNames) > 0 {
					parts = append(parts, "use: "+quoteYAMLList(provNames))
				}
				inserted = true
			}
			continue
		}
		parts = append(parts, e[0]+": "+e[1])
	}
	if !inserted {
		parts = append(parts, "proxies: "+quoteYAMLList(membersFor(name)))
		if len(provNames) > 0 {
			parts = append(parts, "use: "+quoteYAMLList(provNames))
		}
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// rewriteCoreGroupChunk 改写 block 写法核心组 chunk：删除旧 proxies:/use:
// （inline / block / 跨行 flow 均可，含重复键），在 name 行后插入一份新值。
// 非核心组 chunk 原样返回。
func rewriteCoreGroupChunk(chunk []string, childInd int, isCore func(string) bool, membersFor func(string) []string, provNames []string) []string {
	if len(chunk) == 0 {
		return chunk
	}
	// flow 条目单行：  - {name: ..., proxies: [...]}
	first := strings.TrimSpace(stripYAMLComment(chunk[0]))
	if strings.HasPrefix(first, "- ") {
		item := strings.TrimSpace(strings.TrimPrefix(first, "-"))
		if _, bracket, ok := flowInner(item); ok && bracket == '{' {
			indent := chunk[0][:yamlLineIndent(chunk[0])]
			out := []string{indent + "- " + rewriteFlowGroupItem(item, isCore, membersFor, provNames)}
			return append(out, chunk[1:]...)
		}
	}
	name := ""
	nameLine := -1
	for i, ln := range chunk {
		trim := strings.TrimSpace(stripYAMLComment(ln))
		cand := trim
		if strings.HasPrefix(cand, "- ") {
			cand = strings.TrimSpace(strings.TrimPrefix(cand, "-"))
		}
		if yamlLineIndent(ln) <= childInd+2 {
			if k, r, ok := parseYAMLKeyAt(cand); ok && k == "name" {
				name = unquoteYAMLScalar(r)
				nameLine = i
				break
			}
		}
	}
	if !isCore(name) {
		return chunk
	}
	keyInd := groupKeyIndent(chunk, childInd)
	var kept []string
	insertAt := -1
	for i := 0; i < len(chunk); i++ {
		ln := chunk[i]
		trim := strings.TrimSpace(stripYAMLComment(ln))
		ind := yamlLineIndent(ln)
		isMemberKey := false
		memberRest := ""
		if i != nameLine && ind == keyInd {
			if k, r, ok := parseYAMLKeyAt(trim); ok && (k == "proxies" || k == "use") {
				isMemberKey = true
				memberRest = r
			}
		}
		if isMemberKey {
			// 跳过 block 列表项 / 跨行 flow 的后续行，避免旧成员残留成孤儿行
			if memberRest == "" {
				for i+1 < len(chunk) {
					nt := strings.TrimSpace(chunk[i+1])
					if yamlLineIndent(chunk[i+1]) > keyInd && strings.HasPrefix(nt, "-") {
						i++
						continue
					}
					break
				}
			} else if (strings.HasPrefix(memberRest, "[") || strings.HasPrefix(memberRest, "{")) &&
				matchingFlowEnd(memberRest, 0) < 0 {
				joined := memberRest
				for i+1 < len(chunk) && matchingFlowEnd(joined, 0) < 0 {
					i++
					joined += "\n" + stripYAMLComment(chunk[i])
				}
			}
			continue
		}
		kept = append(kept, ln)
		if i == nameLine {
			insertAt = len(kept)
		}
	}
	if insertAt < 0 {
		insertAt = 1
	}
	pad := strings.Repeat(" ", keyInd)
	newLines := []string{pad + "proxies: " + quoteYAMLList(membersFor(name))}
	if len(provNames) > 0 {
		newLines = append(newLines, pad+"use: "+quoteYAMLList(provNames))
	}
	out := append([]string{}, kept[:insertAt]...)
	out = append(out, newLines...)
	out = append(out, kept[insertAt:]...)
	return out
}

var validIdentRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func sanitizeKey(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// mihomoCfgMu serializes the apply/reload step itself.
var mihomoCfgMu sync.Mutex

// mihomoTxnMu serializes read-modify-apply transactions. Every path that reads
// the whole Mihomo config, changes it, and applies it must hold this lock from
// the read through the apply so concurrent saves cannot overwrite one another.
var mihomoTxnMu sync.Mutex

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".mam-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	// fsync the directory so the rename itself survives a crash/power loss,
	// not just the file contents. Best-effort: some filesystems reject it.
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func applyConfigWithRollback(newCfg string) error {
	return applyConfigWithRollbackOpts(newCfg, true)
}

func applyConfigWithRollbackOpts(newCfg string, flushConns bool) error {
	mihomoCfgMu.Lock()
	defer mihomoCfgMu.Unlock()

	oldBytes, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		return err
	}
	if err := atomicWriteFile(*mihomoCfgPath, []byte(newCfg), 0o600); err != nil {
		return err
	}
	if getBackendInfo().Active == "sing-box" {
		oldSB, _ := os.ReadFile(singboxCfgPath)
		cfgBytes, _, cerr := compileSingBoxConfig()
		if cerr != nil {
			_ = atomicWriteFile(*mihomoCfgPath, oldBytes, 0o600)
			return cerr
		}
		if _, verr := validateSingBoxConfig(cfgBytes); verr != nil {
			_ = atomicWriteFile(*mihomoCfgPath, oldBytes, 0o600)
			return verr
		}
		if werr := atomicWriteFile(singboxCfgPath, cfgBytes, 0o600); werr != nil {
			_ = atomicWriteFile(*mihomoCfgPath, oldBytes, 0o600)
			return werr
		}
		if out, err := exec.Command("systemctl", "restart", singboxSvcName).CombinedOutput(); err != nil || !waitProxyServiceReady(singboxSvcName, 20*time.Second) {
			_ = atomicWriteFile(*mihomoCfgPath, oldBytes, 0o600)
			if len(oldSB) > 0 {
				_ = atomicWriteFile(singboxCfgPath, oldSB, 0o600)
				_ = runCmd("systemctl", "restart", singboxSvcName)
			}
			if err != nil {
				return fmt.Errorf("sing-box 重启失败已回滚: %s (%w)", strings.TrimSpace(string(out)), err)
			}
			return fmt.Errorf("sing-box 重启后 Clash API 探活超时，已自动回滚")
		}
		flushLocalDNSCache()
		return nil
	}
	payload, _ := json.Marshal(map[string]string{"path": *mihomoCfgPath})
	b, code, err := mihomoReq("PUT", "/configs?force=true", payload)
	if err != nil || code >= 400 {
		_ = atomicWriteFile(*mihomoCfgPath, oldBytes, 0o600)
		if err != nil {
			return err
		}
		return fmt.Errorf("mihomo reload rejected (%d): %s", code, strings.TrimSpace(string(b)))
	}
	if flushConns {
		flushProxyConnectionsAsync()
	}
	return nil
}

// --- Provider Add / Delete / Use-Toggle in config.yaml ---

// --- proxy-groups chunk 解析（updateRegionUseList / prune / ensure 共用） ---

// splitGroupChunks 返回 proxy-groups section 内各条目 chunk 的起始行号。
func splitGroupChunks(lines []string, gs, ge, childInd int) []int {
	var starts []int
	for i := gs + 1; i < ge; i++ {
		trim := strings.TrimSpace(lines[i])
		if yamlLineIndent(lines[i]) == childInd && (strings.HasPrefix(trim, "- ") || trim == "-") {
			starts = append(starts, i)
		}
	}
	return starts
}

// groupKeyIndent 推断 chunk 内组键（type/use/proxies/filter）的缩进。
func groupKeyIndent(chunk []string, childInd int) int {
	for i, ln := range chunk {
		ind := yamlLineIndent(ln)
		if ind <= childInd {
			continue
		}
		trim := strings.TrimSpace(stripYAMLComment(ln))
		if trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "-") {
			continue
		}
		if _, _, ok := parseYAMLKeyAt(trim); ok {
			_ = i
			return ind
		}
	}
	return childInd + 2
}

// groupChunkName 提取 chunk 的组名；flow 条目返回 isFlow=true。
func groupChunkName(chunk []string, childInd int) (name string, nameLine int, isFlow bool) {
	if len(chunk) == 0 {
		return "", -1, false
	}
	first := strings.TrimSpace(stripYAMLComment(chunk[0]))
	if strings.HasPrefix(first, "- ") {
		item := strings.TrimSpace(strings.TrimPrefix(first, "-"))
		if inner, bracket, ok := flowInner(item); ok && bracket == '{' {
			for _, e := range flowMapEntries(inner) {
				if e[0] == "name" {
					return unquoteYAMLScalar(e[1]), 0, true
				}
			}
			return "", 0, true
		}
	}
	for i, ln := range chunk {
		trim := strings.TrimSpace(stripYAMLComment(ln))
		cand := trim
		if strings.HasPrefix(cand, "- ") {
			cand = strings.TrimSpace(strings.TrimPrefix(cand, "-"))
		}
		if yamlLineIndent(ln) <= childInd+2 {
			if k, r, ok := parseYAMLKeyAt(cand); ok && k == "name" {
				return unquoteYAMLScalar(r), i, false
			}
		}
	}
	return "", -1, false
}

// groupChunkHasKey 判断 chunk 是否含指定组键（block 或 flow 条目）。
func groupChunkHasKey(chunk []string, childInd int, want string) bool {
	_, _, isFlow := groupChunkName(chunk, childInd)
	if isFlow {
		first := strings.TrimSpace(stripYAMLComment(chunk[0]))
		item := strings.TrimSpace(strings.TrimPrefix(first, "-"))
		if inner, bracket, ok := flowInner(item); ok && bracket == '{' {
			for _, e := range flowMapEntries(inner) {
				if e[0] == want {
					return true
				}
			}
		}
		return false
	}
	keyInd := groupKeyIndent(chunk, childInd)
	for _, ln := range chunk {
		if yamlLineIndent(ln) != keyInd {
			continue
		}
		if k, _, ok := parseYAMLKeyAt(strings.TrimSpace(stripYAMLComment(ln))); ok && k == want {
			return true
		}
	}
	return false
}

// isRegionOrCoreGroup 判断组是否属于「挂载地区组」的目标：核心组、
// 自动地区组（规格名，或带 filter 的非 🎯 组——改名后的地区组靠 filter 识别）。
// 业务组（use+proxies 无 filter）与 🎯 钉选组不算，新增订阅不得误伤它们。
func isRegionOrCoreGroup(name string, hasFilter bool) bool {
	if name == "🚀 默认代理" || name == "🐟 漏网之鱼" {
		return true
	}
	if strings.HasPrefix(name, "🎯 ") {
		return false
	}
	for _, spec := range globalRegionSpecs {
		if spec.Name == name {
			return true
		}
	}
	return hasFilter
}

// parseUseItems 解析 use 的值文本：inline flow [a, "b"] 或单个标量。
func parseUseItems(rest string) []string {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return nil
	}
	if inner, bracket, ok := flowInner(rest); ok && bracket == '[' {
		var items []string
		for _, it := range splitYAMLFlowItems(inner) {
			if v := unquoteYAMLScalar(it); v != "" {
				items = append(items, v)
			}
		}
		return items
	}
	if v := unquoteYAMLScalar(rest); v != "" {
		return []string{v}
	}
	return nil
}

// computeUseItems 计算改写后的 use 列表：去重；add 时仅 target 组追加；
// remove 时所有组都删（防悬空），删空且有 fallback 时回退到 fallback。
func computeUseItems(existing []string, name string, add, target bool, fallback string) []string {
	var items []string
	seen := map[string]bool{}
	had := false
	for _, p := range existing {
		if p == name {
			had = true
			if !add {
				continue
			}
		}
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		items = append(items, p)
	}
	if add && target && !seen[name] {
		items = append(items, name)
	}
	if !add && had && len(items) == 0 && fallback != "" && fallback != name {
		items = append(items, fallback)
	}
	return items
}

// rewriteGroupUseChunk 改写单个组 chunk 的 use:（block / inline / flow 条目均可），
// 合并重复 use 键为一份；无 use 且 add&&target 时在 name 行后插入。
func rewriteGroupUseChunk(chunk []string, childInd int, name string, add bool, fallback string) []string {
	gName, nameLine, isFlow := groupChunkName(chunk, childInd)
	target := isRegionOrCoreGroup(gName, groupChunkHasKey(chunk, childInd, "filter"))
	if isFlow {
		first := strings.TrimSpace(stripYAMLComment(chunk[0]))
		item := strings.TrimSpace(strings.TrimPrefix(first, "-"))
		inner, bracket, ok := flowInner(item)
		if !ok || bracket != '{' {
			return chunk
		}
		entries := flowMapEntries(inner)
		var existing []string
		hasUse := false
		for _, e := range entries {
			if e[0] == "use" {
				hasUse = true
				existing = append(existing, parseUseItems(e[1])...)
			}
		}
		if !hasUse && !(add && target) {
			return chunk
		}
		items := computeUseItems(existing, name, add, target, fallback)
		var parts []string
		inserted := false
		for _, e := range entries {
			if e[0] == "use" {
				if !inserted {
					parts = append(parts, "use: "+quoteYAMLList(items))
					inserted = true
				}
				continue
			}
			parts = append(parts, e[0]+": "+e[1])
		}
		if !inserted {
			parts = append(parts, "use: "+quoteYAMLList(items))
		}
		indent := chunk[0][:yamlLineIndent(chunk[0])]
		out := []string{indent + "- {" + strings.Join(parts, ", ") + "}"}
		return append(out, chunk[1:]...)
	}

	keyInd := groupKeyIndent(chunk, childInd)
	var existing []string
	hasUse := false
	var kept []string
	insertAt := -1
	for i := 0; i < len(chunk); i++ {
		ln := chunk[i]
		trim := strings.TrimSpace(stripYAMLComment(ln))
		isUse := false
		useRest := ""
		if yamlLineIndent(ln) == keyInd {
			if k, r, ok := parseYAMLKeyAt(trim); ok && k == "use" {
				isUse = true
				useRest = r
			}
		}
		if isUse {
			hasUse = true
			if insertAt < 0 {
				insertAt = len(kept)
			}
			if useRest == "" {
				// block 写法：use:\n      - sub1
				for i+1 < len(chunk) {
					nt := strings.TrimSpace(stripYAMLComment(chunk[i+1]))
					if yamlLineIndent(chunk[i+1]) > keyInd && strings.HasPrefix(nt, "-") {
						if v := unquoteYAMLScalar(strings.TrimSpace(strings.TrimPrefix(nt, "-"))); v != "" {
							existing = append(existing, v)
						}
						i++
						continue
					}
					break
				}
			} else if strings.HasPrefix(useRest, "[") && matchingFlowEnd(useRest, 0) < 0 {
				joined := useRest
				for i+1 < len(chunk) && matchingFlowEnd(joined, 0) < 0 {
					i++
					joined += "\n" + stripYAMLComment(chunk[i])
				}
				existing = append(existing, parseUseItems(joined)...)
			} else {
				existing = append(existing, parseUseItems(useRest)...)
			}
			continue
		}
		kept = append(kept, ln)
		if i == nameLine && insertAt < 0 && add && target {
			// 无 use 时的插入点先记在 name 行后；若后面发现 use 键会改到 use 原位
			insertAt = len(kept)
		}
	}
	if !hasUse && !(add && target) {
		return chunk
	}
	items := computeUseItems(existing, name, add, target, fallback)
	if insertAt < 0 {
		insertAt = len(kept)
	}
	pad := strings.Repeat(" ", keyInd)
	useLine := pad + "use: " + quoteYAMLList(items)
	out := append([]string{}, kept[:insertAt]...)
	out = append(out, useLine)
	out = append(out, kept[insertAt:]...)
	return out
}

func listProviderUseMap(cfgText string) map[string]bool {
	used := map[string]bool{}
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	gs, ge, rest := topLevelSectionRange(lines, "proxy-groups")
	if gs < 0 {
		return used
	}
	collect := func(items []string) {
		for _, it := range items {
			used[it] = true
		}
	}
	if strings.HasPrefix(strings.TrimSpace(rest), "[") {
		joined, _ := flowSectionText(lines, gs, ge, rest)
		if inner, bracket, ok := flowInner(joined); ok && bracket == '[' {
			for _, item := range splitYAMLFlowItems(inner) {
				if in2, b2, ok2 := flowInner(item); ok2 && b2 == '{' {
					gName := ""
					var items []string
					for _, e := range flowMapEntries(in2) {
						if e[0] == "name" {
							gName = unquoteYAMLScalar(e[1])
						}
						if e[0] == "use" {
							items = append(items, parseUseItems(e[1])...)
						}
					}
					if !strings.HasPrefix(gName, "🎯 ") {
						collect(items)
					}
				}
			}
		}
		return used
	}
	childInd := sectionChildIndent(lines, gs, ge)
	if childInd < 0 {
		return used
	}
	starts := splitGroupChunks(lines, gs, ge, childInd)
	for k, st := range starts {
		en := ge
		if k+1 < len(starts) {
			en = starts[k+1]
		}
		chunk := lines[st:en]
		gName, _, isFlow := groupChunkName(chunk, childInd)
		if strings.HasPrefix(gName, "🎯 ") {
			continue
		}
		if isFlow {
			first := strings.TrimSpace(stripYAMLComment(chunk[0]))
			item := strings.TrimSpace(strings.TrimPrefix(first, "-"))
			if inner, bracket, ok := flowInner(item); ok && bracket == '{' {
				for _, e := range flowMapEntries(inner) {
					if e[0] == "use" {
						collect(parseUseItems(e[1]))
					}
				}
			}
			continue
		}
		keyInd := groupKeyIndent(chunk, childInd)
		for i := 0; i < len(chunk); i++ {
			if yamlLineIndent(chunk[i]) != keyInd {
				continue
			}
			k2, r, ok := parseYAMLKeyAt(strings.TrimSpace(stripYAMLComment(chunk[i])))
			if !ok || k2 != "use" {
				continue
			}
			if r == "" {
				for i+1 < len(chunk) {
					nt := strings.TrimSpace(stripYAMLComment(chunk[i+1]))
					if yamlLineIndent(chunk[i+1]) > keyInd && strings.HasPrefix(nt, "-") {
						if v := unquoteYAMLScalar(strings.TrimSpace(strings.TrimPrefix(nt, "-"))); v != "" {
							used[v] = true
						}
						i++
						continue
					}
					break
				}
			} else if strings.HasPrefix(r, "[") && matchingFlowEnd(r, 0) < 0 {
				joined := r
				for i+1 < len(chunk) && matchingFlowEnd(joined, 0) < 0 {
					i++
					joined += "\n" + stripYAMLComment(chunk[i])
				}
				collect(parseUseItems(joined))
			} else {
				collect(parseUseItems(r))
			}
		}
	}
	return used
}

func addProviderToConfig(cfgText, name, subURL string, interval int, mountRegions bool) (string, error) {
	if !validIdentRe.MatchString(name) {
		return "", fmt.Errorf("订阅名称仅支持字母、数字、下划线或短横线（1-32位）")
	}
	subURL = strings.TrimSpace(subURL)
	if hasUnsafeLineChars(subURL) {
		return "", fmt.Errorf("订阅 URL 包含非法控制符或换行符")
	}
	for _, existing := range extractProviderNamesAll(cfgText) {
		if existing == name {
			return "", fmt.Errorf("订阅 %q 已存在", name)
		}
	}
	if interval < 60 {
		interval = 3600
	}
	entryLines := []string{
		"  " + name + ":",
		"    type: http",
		fmt.Sprintf("    url: %q", subURL),
		fmt.Sprintf("    path: %q", "./providers/"+name+".yaml"),
		fmt.Sprintf("    interval: %d", interval),
		"    health-check:",
		"      enable: true",
		"      url: http://cp.cloudflare.com/generate_204",
		"      interval: 300",
	}
	flowEntry := fmt.Sprintf("%s: {type: http, url: %q, path: %q, interval: %d, health-check: {enable: true, url: http://cp.cloudflare.com/generate_204, interval: 300}}",
		name, subURL, "./providers/"+name+".yaml", interval)
	res, err := insertProviderEntry(cfgText, entryLines, flowEntry)
	if err != nil {
		return "", err
	}
	if mountRegions {
		res = updateRegionUseList(res, name, true, "")
	}
	return res, nil
}

// insertProviderEntry 把 provider 条目插入 proxy-providers 段
// （block 段尾 / flow 父级并入 / 无段时在 proxy-groups 前新建），不产生重复键。
func insertProviderEntry(cfgText string, entryLines []string, flowEntry string) (string, error) {
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	gs, _, _ := topLevelSectionRange(lines, "proxy-groups")
	if gs < 0 {
		return "", fmt.Errorf("proxy-groups section not found")
	}
	ps, pe, rest := topLevelSectionRange(lines, "proxy-providers")
	var out []string
	switch {
	case ps < 0:
		// 无 proxy-providers 段：在 proxy-groups 前新建整段
		out = append(out, lines[:gs]...)
		out = append(out, "proxy-providers:")
		out = append(out, entryLines...)
		out = append(out, lines[gs:]...)
	case strings.HasPrefix(strings.TrimSpace(rest), "{"):
		// flow 父级：空 {} 直接展开为标准 block 写法（兼容全新 Docker 模板）；非空 flow 并入 flow map
		joined, flowEnd := flowSectionText(lines, ps, pe, rest)
		inner, bracket, ok := flowInner(joined)
		if !ok || bracket != '{' {
			return "", fmt.Errorf("proxy-providers flow 写法无法解析，请先改为 block 写法")
		}
		out = append(out, lines[:ps]...)
		if strings.TrimSpace(inner) == "" {
			out = append(out, "proxy-providers:")
			out = append(out, entryLines...)
		} else {
			merged := flowEntry + ", " + strings.TrimSpace(inner)
			out = append(out, "proxy-providers: {"+merged+"}")
		}
		out = append(out, lines[flowEnd:pe]...)
		out = append(out, lines[pe:]...)
	default:
		// block 父级：插到段尾（尾部空行/注释归下一段，插在其前）
		insertAt := pe
		for insertAt > ps+1 {
			t := strings.TrimSpace(lines[insertAt-1])
			if t == "" || strings.HasPrefix(t, "#") {
				insertAt--
				continue
			}
			break
		}
		out = append(out, lines[:insertAt]...)
		out = append(out, entryLines...)
		out = append(out, lines[insertAt:]...)
	}
	return strings.Join(out, "\n"), nil
}

func deleteProviderFromConfig(cfgText, name string) (string, error) {
	names := extractProviderNamesAll(cfgText)
	found := false
	var others []string
	for _, n := range names {
		if n == name {
			found = true
		} else {
			others = append(others, n)
		}
	}
	if !found {
		return "", fmt.Errorf("订阅 %q 不存在", name)
	}
	sort.Strings(others)
	fallback := ""
	if len(others) > 0 {
		fallback = others[0]
	}

	res, err := removeProviderEntry(cfgText, name, len(others) == 0)
	if err != nil {
		return "", err
	}
	res = updateRegionUseList(res, name, false, fallback)
	if len(others) == 0 {
		res, _ = pruneEmptyAutoGroups(res)
		res = syncCoreSelectorGroups(res)
		res = ensureNonEmptyGroups(res)
	}
	return res, nil
}

// removeProviderEntry 从 proxy-providers 段删除指定条目（block/flow/引号键均可）；
// normalizeEmpty 为真且删后段空时规整为 proxy-providers: {}。
func removeProviderEntry(cfgText, name string, normalizeEmpty bool) (string, error) {
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	ps, pe, rest := topLevelSectionRange(lines, "proxy-providers")
	var out []string
	if ps >= 0 && strings.HasPrefix(strings.TrimSpace(rest), "{") {
		joined, flowEnd := flowSectionText(lines, ps, pe, rest)
		inner, bracket, ok := flowInner(joined)
		if !ok || bracket != '{' {
			return "", fmt.Errorf("proxy-providers flow 写法无法解析，请先改为 block 写法")
		}
		var kept []string
		for _, e := range flowMapEntries(inner) {
			if e[0] != name {
				kept = append(kept, e[0]+": "+e[1])
			}
		}
		out = append(out, lines[:ps]...)
		if len(kept) == 0 {
			out = append(out, "proxy-providers: {}")
		} else {
			out = append(out, "proxy-providers: {"+strings.Join(kept, ", ")+"}")
		}
		out = append(out, lines[flowEnd:pe]...)
		out = append(out, lines[pe:]...)
	} else if ps >= 0 {
		childInd := sectionChildIndent(lines, ps, pe)
		out = append(out, lines[:ps+1]...)
		if childInd >= 0 {
			// 按直属子键切分条目，删除目标条目（引号键亦可），保留其尾部注释/空行
			var starts []int
			for i := ps + 1; i < pe; i++ {
				if yamlLineIndent(lines[i]) != childInd {
					continue
				}
				trim := strings.TrimSpace(stripYAMLComment(lines[i]))
				if trim == "" || strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "-") {
					continue
				}
				if _, _, ok := parseYAMLKeyAt(trim); ok {
					starts = append(starts, i)
				}
			}
			if len(starts) == 0 {
				out = append(out, lines[ps+1:pe]...)
			} else {
				out = append(out, lines[ps+1:starts[0]]...)
				for k, st := range starts {
					en := pe
					if k+1 < len(starts) {
						en = starts[k+1]
					}
					k2, _, _ := parseYAMLKeyAt(strings.TrimSpace(stripYAMLComment(lines[st])))
					if k2 == name {
						// 保留条目尾部的空行/注释（多半归下一条目）
						tail := en
						for tail > st+1 {
							t := strings.TrimSpace(lines[tail-1])
							if t == "" || strings.HasPrefix(t, "#") {
								tail--
								continue
							}
							break
						}
						out = append(out, lines[tail:en]...)
						continue
					}
					out = append(out, lines[st:en]...)
				}
			}
		} else {
			out = append(out, lines[ps+1:pe]...)
		}
		out = append(out, lines[pe:]...)
		if normalizeEmpty {
			// 删光所有订阅：将空 block 规整为 proxy-providers: {}，避免 YAML 解析为空值
			for i, ln := range out {
				if k, r, ok := topLevelYAMLKey(ln); ok && k == "proxy-providers" && r == "" {
					out[i] = "proxy-providers: {}"
					break
				}
			}
		}
	} else {
		out = lines
	}
	return strings.Join(out, "\n"), nil
}

// groupUseState 返回 chunk 的 use 状态：是否有 use 键、其条目、是否有 proxies 键。
func groupUseState(chunk []string, childInd int) (hasUse bool, items []string, hasProxies bool) {
	_, _, isFlow := groupChunkName(chunk, childInd)
	if isFlow {
		first := strings.TrimSpace(stripYAMLComment(chunk[0]))
		item := strings.TrimSpace(strings.TrimPrefix(first, "-"))
		if inner, bracket, ok := flowInner(item); ok && bracket == '{' {
			for _, e := range flowMapEntries(inner) {
				switch e[0] {
				case "use":
					hasUse = true
					items = append(items, parseUseItems(e[1])...)
				case "proxies":
					hasProxies = true
				}
			}
		}
		return
	}
	keyInd := groupKeyIndent(chunk, childInd)
	for i := 0; i < len(chunk); i++ {
		if yamlLineIndent(chunk[i]) != keyInd {
			continue
		}
		k, r, ok := parseYAMLKeyAt(strings.TrimSpace(stripYAMLComment(chunk[i])))
		if !ok {
			continue
		}
		switch k {
		case "proxies":
			hasProxies = true
		case "use":
			hasUse = true
			if r == "" {
				for i+1 < len(chunk) {
					nt := strings.TrimSpace(stripYAMLComment(chunk[i+1]))
					if yamlLineIndent(chunk[i+1]) > keyInd && strings.HasPrefix(nt, "-") {
						if v := unquoteYAMLScalar(strings.TrimSpace(strings.TrimPrefix(nt, "-"))); v != "" {
							items = append(items, v)
						}
						i++
						continue
					}
					break
				}
			} else if strings.HasPrefix(r, "[") && matchingFlowEnd(r, 0) < 0 {
				joined := r
				for i+1 < len(chunk) && matchingFlowEnd(joined, 0) < 0 {
					i++
					joined += "\n" + stripYAMLComment(chunk[i])
				}
				items = append(items, parseUseItems(joined)...)
			} else {
				items = append(items, parseUseItems(r)...)
			}
		}
	}
	return
}

func pruneEmptyAutoGroups(cfgText string) (string, []string) {
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	gs, ge, rest := topLevelSectionRange(lines, "proxy-groups")
	if gs < 0 || strings.HasPrefix(strings.TrimSpace(rest), "[") {
		return cfgText, nil
	}
	childInd := sectionChildIndent(lines, gs, ge)
	if childInd < 0 {
		return cfgText, nil
	}
	starts := splitGroupChunks(lines, gs, ge, childInd)
	if len(starts) == 0 {
		return cfgText, nil
	}
	var out []string
	var removed []string
	out = append(out, lines[:starts[0]]...)
	for k, st := range starts {
		en := ge
		if k+1 < len(starts) {
			en = starts[k+1]
		}
		chunk := lines[st:en]
		gName, _, _ := groupChunkName(chunk, childInd)
		hasUse, items, _ := groupUseState(chunk, childInd)
		if gName != "" && !protectedGroups[gName] && hasUse && len(items) == 0 {
			removed = append(removed, gName)
			continue
		}
		out = append(out, chunk...)
	}
	out = append(out, lines[ge:]...)
	return strings.Join(out, "\n"), removed
}

func ensureNonEmptyGroups(cfgText string) string {
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	gs, ge, rest := topLevelSectionRange(lines, "proxy-groups")
	if gs < 0 || strings.HasPrefix(strings.TrimSpace(rest), "[") {
		return cfgText
	}
	childInd := sectionChildIndent(lines, gs, ge)
	if childInd < 0 {
		return cfgText
	}
	starts := splitGroupChunks(lines, gs, ge, childInd)
	if len(starts) == 0 {
		return cfgText
	}
	var out []string
	out = append(out, lines[:starts[0]]...)
	for k, st := range starts {
		en := ge
		if k+1 < len(starts) {
			en = starts[k+1]
		}
		chunk := lines[st:en]
		hasUse, items, hasProxies := groupUseState(chunk, childInd)
		if hasUse && len(items) == 0 && !hasProxies {
			_, _, isFlow := groupChunkName(chunk, childInd)
			if isFlow {
				first := strings.TrimSpace(stripYAMLComment(chunk[0]))
				item := strings.TrimSpace(strings.TrimPrefix(first, "-"))
				if inner, bracket, ok := flowInner(item); ok && bracket == '{' {
					indent := chunk[0][:yamlLineIndent(chunk[0])]
					merged := strings.TrimSpace(inner)
					if merged != "" {
						merged += ", "
					}
					merged += "proxies: [DIRECT]"
					chunk = append([]string{indent + "- {" + merged + "}"}, chunk[1:]...)
				}
			} else {
				keyInd := groupKeyIndent(chunk, childInd)
				insertAt := len(chunk)
				for insertAt > 0 {
					t := strings.TrimSpace(chunk[insertAt-1])
					if t == "" || strings.HasPrefix(t, "#") {
						insertAt--
						continue
					}
					break
				}
				nc := append([]string{}, chunk[:insertAt]...)
				nc = append(nc, strings.Repeat(" ", keyInd)+"proxies: [DIRECT]")
				nc = append(nc, chunk[insertAt:]...)
				chunk = nc
			}
		}
		out = append(out, chunk...)
	}
	out = append(out, lines[ge:]...)
	return strings.Join(out, "\n")
}

// updateRegionUseList 挂载/卸载订阅到地区组：
//   - add=true：仅核心组与地区组（规格名或带 filter）追加，业务组/🎯 组不误伤；
//     无 use 的地区组新建 use（block/inline/flow 条目均可，不产生重复 use 键）。
//   - add=false：所有组的 use 都删除该 provider（防删订阅后悬空引用），
//     删空时回退 fallback（若有）。
func updateRegionUseList(cfgText, name string, add bool, fallback string) string {
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	gs, ge, rest := topLevelSectionRange(lines, "proxy-groups")
	if gs < 0 {
		return cfgText
	}
	if strings.HasPrefix(strings.TrimSpace(rest), "[") {
		// 整段 flow：转 block 条目逐个改写
		joined, flowEnd := flowSectionText(lines, gs, ge, rest)
		inner, bracket, ok := flowInner(joined)
		if !ok || bracket != '[' {
			return cfgText
		}
		var out []string
		out = append(out, lines[:gs]...)
		out = append(out, "proxy-groups:")
		for _, item := range splitYAMLFlowItems(inner) {
			chunk := []string{"  - " + item}
			out = append(out, rewriteGroupUseChunk(chunk, 2, name, add, fallback)...)
		}
		out = append(out, lines[flowEnd:ge]...)
		out = append(out, lines[ge:]...)
		return strings.Join(out, "\n")
	}
	childInd := sectionChildIndent(lines, gs, ge)
	if childInd < 0 {
		return cfgText
	}
	starts := splitGroupChunks(lines, gs, ge, childInd)
	if len(starts) == 0 {
		return cfgText
	}
	var out []string
	out = append(out, lines[:starts[0]]...)
	for k, st := range starts {
		en := ge
		if k+1 < len(starts) {
			en = starts[k+1]
		}
		out = append(out, rewriteGroupUseChunk(lines[st:en], childInd, name, add, fallback)...)
	}
	out = append(out, lines[ge:]...)
	return strings.Join(out, "\n")
}

// --- HTTP Handlers ---

func handleProviderAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	var body struct {
		Name         string `json:"name"`
		URL          string `json:"url"`
		Interval     int    `json:"interval"`
		MountRegions bool   `json:"mount_regions"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" || strings.TrimSpace(body.URL) == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "请填写订阅名称和订阅地址"})
		return
	}
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	updated, err := addProviderToConfig(string(raw), strings.TrimSpace(body.Name), strings.TrimSpace(body.URL), body.Interval, body.MountRegions)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := applyConfigWithRollback(updated); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func handleProviderDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete && r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "DELETE/POST only"})
		return
	}
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	name := strings.TrimPrefix(r.URL.Path, "/api/mam/providers/")
	name = strings.TrimSpace(name)
	if name == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "name required"})
		return
	}
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	updated, err := deleteProviderFromConfig(string(raw), name)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	// 若删光订阅顺带清理了空壳地区组，将指向已删组的规则回退到现存核心组/DIRECT
	if len(extractProviderNamesAll(updated)) == 0 {
		st := loadRulesState()
		liveGroups := map[string]bool{}
		for _, g := range collectSectionItemNames(updated, "proxy-groups") {
			liveGroups[g] = true
		}
		fallbackTarget := resolveCoreGroupTargets(updated).Default
		reassigned := false
		for i := range st.Items {
			t := st.Items[i].Target
			if t != "" && t != "DIRECT" && t != "REJECT" && !protectedGroups[t] && !liveGroups[t] {
				st.Items[i].Target = fallbackTarget
				reassigned = true
			}
		}
		if reassigned {
			if updated2, err := replaceRulesSectionInConfig(updated, st); err == nil {
				updated = updated2
			}
			_ = saveRulesStateFile(st)
		}
	}
	if err := applyConfigWithRollback(updated); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid provider name"})
		return
	}
	_ = os.Remove(filepath.Join(filepath.Dir(*mihomoCfgPath), "providers", name+".yaml"))
	writeJSON(w, 200, map[string]any{"ok": true})
}

func handleProviderMountToggle(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	var body struct {
		Name  string `json:"name"`
		Mount bool   `json:"mount"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Name == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "name required"})
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if !validIdentRe.MatchString(body.Name) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "订阅名称只能包含字母、数字、横线或下划线"})
		return
	}
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	fallback := ""
	for _, k := range extractProviderNamesAll(string(raw)) {
		if k != body.Name {
			fallback = k
			break
		}
	}
	updated := updateRegionUseList(string(raw), body.Name, body.Mount, fallback)
	if err := applyConfigWithRollback(updated); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func handleManagedRulesGet(w http.ResponseWriter, r *http.Request) {
	st := loadRulesState()
	writeJSON(w, 200, map[string]any{
		"ok":       true,
		"items":    st.Items,
		"presets":  presetRuleCatalog(),
		"revision": stateRevision(st),
	})
}

func flushProxyConnectionsAsync() {
	go func() {
		_, _, _ = mihomoReq("DELETE", "/connections", nil)
	}()
}

func handleManagedRulesSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "PUT/POST only"})
		return
	}
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	var payload struct {
		Items        []RuleItem `json:"items"`
		CloseConns   *bool      `json:"close_conns"`
		BaseRevision string     `json:"base_revision"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	for _, it := range payload.Items {
		if hasUnsafeLineChars(it.Key) || hasUnsafeLineChars(it.Target) || hasUnsafeLineChars(it.URL) || hasUnsafeLineChars(it.Format) || hasUnsafeLineChars(it.Name) {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "规则字段包含非法控制符或换行符"})
			return
		}
	}
	if staleStateRevision(loadRulesState(), payload.BaseRevision) {
		writeJSON(w, 409, map[string]any{"ok": false, "code": "revision_conflict", "error": "规则配置已被其他页面修改，请刷新后重试"})
		return
	}
	body := RulesState{Items: enforcePinnedRuleOrder(payload.Items)}
	body.Items, _ = repairKnownGhostRules(body.Items)
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	updated, err := replaceRulesSectionInConfig(string(raw), body)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	closeConns := true
	if payload.CloseConns != nil {
		closeConns = *payload.CloseConns
	}
	// Save rules-state before apply so sing-box compiler sees the new state; rollback state on apply failure
	rulesMu.Lock()
	prevStateBytes, prevStateErr := os.ReadFile(*rulesStatePath)
	hadPrevState := (prevStateErr == nil)
	err = saveRulesStateFile(body)
	rulesMu.Unlock()
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := applyConfigWithRollbackOpts(updated, closeConns); err != nil {
		rulesMu.Lock()
		if hadPrevState {
			_ = atomicWriteFile(*rulesStatePath, prevStateBytes, 0o600)
		} else {
			_ = os.Remove(*rulesStatePath)
		}
		rulesMu.Unlock()
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	persisted := loadRulesState()
	writeJSON(w, 200, map[string]any{"ok": true, "count": len(body.Items), "conns_flushed": closeConns, "revision": stateRevision(persisted)})
}

// --- Full MetaCubeX/meta-rules-dat Official MRS Catalog ---

type MRSCatalogCache struct {
	UpdatedAt string   `json:"updated_at"`
	Geosite   []string `json:"geosite"`
	Geoip     []string `json:"geoip"`
}

var catalogMu sync.Mutex

func ghGetJSON(targetURL string) ([]byte, error) {
	doReq := func(cli *http.Client) ([]byte, int, error) {
		req, err := http.NewRequest("GET", targetURL, nil)
		if err != nil {
			return nil, 0, err
		}
		req.Header.Set("User-Agent", "mam-panel")
		if token := githubAPIToken(); token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, 0, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		if err != nil {
			return nil, resp.StatusCode, err
		}
		return b, resp.StatusCode, nil
	}
	proxyURL, _ := url.Parse("http://127.0.0.1:7890")
	cliProxy := &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)},
	}
	b, status, err := doReq(cliProxy)
	// 代理失败、超时、或出口 IP 触发 GitHub 匿名限流 (403/429) / 5xx 时，
	// 强制通过物理网卡直连（绕过 utun 透明代理，换用宽带本地 IP 配额）重试一次
	if err != nil || status == 403 || status == 429 || status >= 500 {
		physIface := detectPhysicalIface()
		cliDirect := &http.Client{
			Timeout: 12 * time.Second,
			Transport: &http.Transport{
				DialContext:       newPhysicalDirectDialer(10*time.Second, physIface, "tcp").DialContext,
				DisableKeepAlives: true,
			},
		}
		if b2, st2, err2 := doReq(cliDirect); err2 == nil && st2 < 400 {
			return b2, nil
		} else if err != nil && err2 != nil {
			return nil, err2
		} else if err != nil {
			b, status, err = b2, st2, nil
		}
	}
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("github api %d: %s", status, strings.TrimSpace(string(b)))
	}
	return b, nil
}

func fetchMetaCubeXCatalog() (*MRSCatalogCache, error) {
	type treeResp struct {
		Tree []struct {
			Path string `json:"path"`
			SHA  string `json:"sha"`
		} `json:"tree"`
	}
	parseTree := func(u string) (treeResp, error) {
		var tr treeResp
		b, err := ghGetJSON(u)
		if err != nil {
			return tr, err
		}
		return tr, json.Unmarshal(b, &tr)
	}
	root, err := parseTree("https://api.github.com/repos/MetaCubeX/meta-rules-dat/git/trees/meta")
	if err != nil {
		return nil, err
	}
	geoSHA := ""
	for _, x := range root.Tree {
		if x.Path == "geo" {
			geoSHA = x.SHA
			break
		}
	}
	if geoSHA == "" {
		return nil, fmt.Errorf("geo tree not found in meta-rules-dat")
	}
	geo, err := parseTree("https://api.github.com/repos/MetaCubeX/meta-rules-dat/git/trees/" + geoSHA)
	if err != nil {
		return nil, err
	}
	var gsSHA, giSHA string
	for _, x := range geo.Tree {
		if x.Path == "geosite" {
			gsSHA = x.SHA
		} else if x.Path == "geoip" {
			giSHA = x.SHA
		}
	}
	extractMRS := func(sha string) ([]string, error) {
		if sha == "" {
			return nil, nil
		}
		tr, err := parseTree("https://api.github.com/repos/MetaCubeX/meta-rules-dat/git/trees/" + sha)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, x := range tr.Tree {
			if strings.HasSuffix(x.Path, ".mrs") {
				names = append(names, strings.TrimSuffix(x.Path, ".mrs"))
			}
		}
		sort.Strings(names)
		return names, nil
	}
	gs, err := extractMRS(gsSHA)
	if err != nil {
		return nil, err
	}
	gi, err := extractMRS(giSHA)
	if err != nil {
		return nil, err
	}
	cat := &MRSCatalogCache{
		UpdatedAt: time.Now().Format(time.RFC3339),
		Geosite:   gs,
		Geoip:     gi,
	}
	if b, err := json.Marshal(cat); err == nil {
		_ = os.MkdirAll(filepath.Dir(*mrsCatalogCachePath), 0o755)
		_ = os.WriteFile(*mrsCatalogCachePath, b, 0o644)
	}
	return cat, nil
}

func getOrFetchCatalog(forceRefresh bool) (*MRSCatalogCache, error) {
	catalogMu.Lock()
	defer catalogMu.Unlock()
	if !forceRefresh {
		if b, err := os.ReadFile(*mrsCatalogCachePath); err == nil {
			var cat MRSCatalogCache
			if json.Unmarshal(b, &cat) == nil && len(cat.Geosite) > 0 {
				if ts, err := time.Parse(time.RFC3339, cat.UpdatedAt); err == nil && time.Since(ts) < 24*time.Hour {
					return &cat, nil
				}
			}
		}
	}
	return fetchMetaCubeXCatalog()
}

func handleMRSCatalog(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	kind := r.URL.Query().Get("kind") // all | geosite | geoip
	refresh := r.URL.Query().Get("refresh") == "1"

	cat, err := getOrFetchCatalog(refresh)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	type catEntry struct {
		Name string `json:"name"`
		Kind string `json:"kind"` // mrs_domain | mrs_ipcidr
		Key  string `json:"key"`
		URL  string `json:"url"`
	}
	var matches []catEntry
	limit := 80
	if kind != "geoip" {
		for _, name := range cat.Geosite {
			if q == "" || strings.Contains(strings.ToLower(name), q) {
				matches = append(matches, catEntry{
					Name: "geosite:" + name,
					Kind: "mrs_domain",
					Key:  "mrs-gs-" + sanitizeKey(name),
					URL:  mrsDomainBase + name + ".mrs",
				})
				if len(matches) >= limit {
					break
				}
			}
		}
	}
	if kind != "geosite" && len(matches) < limit {
		for _, name := range cat.Geoip {
			if q == "" || strings.Contains(strings.ToLower(name), q) {
				matches = append(matches, catEntry{
					Name: "geoip:" + name,
					Kind: "mrs_ipcidr",
					Key:  "mrs-gi-" + sanitizeKey(name),
					URL:  mrsIPBase + name + ".mrs",
				})
				if len(matches) >= limit {
					break
				}
			}
		}
	}
	writeJSON(w, 200, map[string]any{
		"ok":            true,
		"updated_at":    cat.UpdatedAt,
		"geosite_total": len(cat.Geosite),
		"geoip_total":   len(cat.Geoip),
		"items":         matches,
	})
}

// --- Business Proxy Group Add / Delete (Bi-directional sync with rules) ---

var protectedGroups = map[string]bool{
	"🚀 默认代理": true,
	"🐟 漏网之鱼": true,
}

// insertGroupBlocks 把新组 block 插入 proxy-groups 段：优先 🐟 漏网之鱼 之前，
// 无此组则段尾；整段 flow 时先转 block 条目。段外插入会生成非法结构，故无段时报错。
func insertGroupBlocks(cfgText, block string) (string, error) {
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	gs, ge, rest := topLevelSectionRange(lines, "proxy-groups")
	if gs < 0 {
		return "", fmt.Errorf("proxy-groups section not found")
	}
	blockLines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
	if strings.HasPrefix(strings.TrimSpace(rest), "[") {
		joined, flowEnd := flowSectionText(lines, gs, ge, rest)
		inner, bracket, ok := flowInner(joined)
		if !ok || bracket != '[' {
			return "", fmt.Errorf("proxy-groups flow 写法无法解析，请先改为 block 写法")
		}
		var out []string
		out = append(out, lines[:gs]...)
		out = append(out, "proxy-groups:")
		for _, item := range splitYAMLFlowItems(inner) {
			out = append(out, "  - "+item)
		}
		out = append(out, blockLines...)
		out = append(out, lines[flowEnd:ge]...)
		out = append(out, lines[ge:]...)
		return strings.Join(out, "\n"), nil
	}
	childInd := sectionChildIndent(lines, gs, ge)
	insertAt := ge
	if childInd >= 0 {
		starts := splitGroupChunks(lines, gs, ge, childInd)
		for k, st := range starts {
			en := ge
			if k+1 < len(starts) {
				en = starts[k+1]
			}
			if n, _, _ := groupChunkName(lines[st:en], childInd); n == "🐟 漏网之鱼" {
				insertAt = st
				break
			}
		}
	}
	if insertAt == ge {
		for insertAt > gs+1 {
			t := strings.TrimSpace(lines[insertAt-1])
			if t == "" || strings.HasPrefix(t, "#") {
				insertAt--
				continue
			}
			break
		}
	}
	out := append([]string{}, lines[:insertAt]...)
	out = append(out, blockLines...)
	out = append(out, lines[insertAt:]...)
	return strings.Join(out, "\n"), nil
}

func addBusinessGroupToConfig(cfgText, name string, members []string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || hasUnsafeLineChars(name) || strings.ContainsAny(name, "\"\\:") {
		return "", fmt.Errorf("策略组名称不能为空且不能包含控制符、引号、反斜杠或冒号")
	}
	for _, g := range collectSectionItemNames(cfgText, "proxy-groups") {
		if g == name {
			return "", fmt.Errorf("策略组 %q 已存在", name)
		}
	}
	var useProviders []string
	if len(members) == 0 {
		useProviders = extractProviderNamesAll(cfgText)
		sort.Strings(useProviders)
		members = []string{"DIRECT"}
	}
	var quoted []string
	for _, m := range members {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		if hasUnsafeLineChars(m) {
			return "", fmt.Errorf("策略组成员包含非法控制符或换行符")
		}
		quoted = append(quoted, fmt.Sprintf(`%q`, m))
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "  - name: %q\n    type: select\n", name)
	if len(useProviders) > 0 {
		fmt.Fprintf(&sb, "    use: %s\n", quoteYAMLList(useProviders))
	}
	fmt.Fprintf(&sb, "    proxies: [%s]\n", strings.Join(quoted, ", "))
	merged, err := insertGroupBlocks(cfgText, sb.String())
	if err != nil {
		return "", err
	}
	return syncCoreSelectorGroups(merged), nil
}

type globalRegionSpec struct {
	Name    string
	Pattern string
}

var globalRegionSpecs = []globalRegionSpec{
	{Name: "🇭🇰 香港节点", Pattern: `(?i)🇭🇰|香港|Hong\s*Kong|\bHK\b|HKG|HKT|HGC`},
	{Name: "🇯🇵 日本节点", Pattern: `(?i)🇯🇵|日本|东京|大阪|Tokyo|Osaka|Japan|\bJP\b`},
	{Name: "🇸🇬 新加坡节点", Pattern: `(?i)🇸🇬|新加坡|狮城|Singapore|\bSG\b|SGP`},
	{Name: "🇹🇼 台湾节点", Pattern: `(?i)🇹🇼|台湾|台北|新北|彰化|Taiwan|Taipei|\bTW\b`},
	{Name: "🇺🇸 美国节点", Pattern: `(?i)🇺🇸|美国|洛杉矶|圣何塞|硅谷|西雅图|纽约|芝加哥|达拉斯|United\s*States|America|\bUS\b|USA`},
	{Name: "🇰🇷 韩国节点", Pattern: `(?i)🇰🇷|韩国|首尔|春川|Korea|Seoul|\bKR\b`},
	{Name: "🇬🇧 英国节点", Pattern: `(?i)🇬🇧|英国|伦敦|United\s*Kingdom|Britain|London|\bUK\b|\bGB\b`},
	{Name: "🇩🇪 德国节点", Pattern: `(?i)🇩🇪|德国|法兰克福|柏林|Germany|Frankfurt|\bDE\b`},
	{Name: "🇳🇱 荷兰节点", Pattern: `(?i)🇳🇱|荷兰|阿姆斯特丹|Netherlands|Holland|Amsterdam|\bNL\b`},
	{Name: "🇳🇴 挪威节点", Pattern: `(?i)🇳🇴|挪威|奥斯陆|Norway|Oslo|\bNO\b`},
	{Name: "🇫🇷 法国节点", Pattern: `(?i)🇫🇷|法国|巴黎|France|Paris|\bFR\b`},
	{Name: "🇦🇹 奥地利节点", Pattern: `(?i)🇦🇹|奥地利|维也纳|Austria|Vienna|\bAT\b`},
	{Name: "🇨🇭 瑞士节点", Pattern: `(?i)🇨🇭|瑞士|苏黎世|Switzerland|Zurich|\bCH\b`},
	{Name: "🇸🇪 瑞典节点", Pattern: `(?i)🇸🇪|瑞典|斯德哥尔摩|Sweden|Stockholm|\bSE\b`},
	{Name: "🇫🇮 芬兰节点", Pattern: `(?i)🇫🇮|芬兰|赫尔辛基|Finland|Helsinki|\bFI\b`},
	{Name: "🇮🇪 爱尔兰节点", Pattern: `(?i)🇮🇪|爱尔兰|都柏林|Ireland|Dublin|\bIE\b`},
	{Name: "🇵🇱 波兰节点", Pattern: `(?i)🇵🇱|波兰|华沙|Poland|Warsaw|\bPL\b`},
	{Name: "🇮🇹 意大利节点", Pattern: `(?i)🇮🇹|意大利|米兰|罗马|Italy|Milan|\bIT\b`},
	{Name: "🇪🇸 西班牙节点", Pattern: `(?i)🇪🇸|西班牙|马德里|Spain|Madrid|\bES\b`},
	{Name: "🇷🇺 俄罗斯节点", Pattern: `(?i)🇷🇺|俄罗斯|莫斯科|圣彼得堡|Russia|Moscow|\bRU\b`},
	{Name: "🇹🇷 土耳其节点", Pattern: `(?i)🇹🇷|土耳其|伊斯坦布尔|Turkey|Istanbul|\bTR\b`},
	{Name: "🇨🇦 加拿大节点", Pattern: `(?i)🇨🇦|加拿大|多伦多|温哥华|蒙特利尔|Canada|Toronto|Vancouver|\bCA\b`},
	{Name: "🇦🇺 澳大利亚节点", Pattern: `(?i)🇦🇺|澳大利亚|澳洲|悉尼|墨尔本|Australia|Sydney|\bAU\b`},
	{Name: "🇮🇳 印度节点", Pattern: `(?i)🇮🇳|印度|孟买|德里|India|Mumbai|\bIN\b`},
	{Name: "🇦🇷 阿根廷节点", Pattern: `(?i)🇦🇷|阿根廷|布宜诺斯艾利斯|Argentina|\bAR\b`},
	{Name: "🇧🇷 巴西节点", Pattern: `(?i)🇧🇷|巴西|圣保罗|Brazil|Sao\s*Paulo|\bBR\b`},
	{Name: "🇻🇳 越南节点", Pattern: `(?i)🇻🇳|越南|胡志明|河内|Vietnam|\bVN\b`},
	{Name: "🇹🇭 泰国节点", Pattern: `(?i)🇹🇭|泰国|曼谷|Thailand|Bangkok|\bTH\b`},
	{Name: "🇲🇾 马来西亚节点", Pattern: `(?i)🇲🇾|马来西亚|吉隆坡|Malaysia|\bMY\b`},
	{Name: "🇵🇭 菲律宾节点", Pattern: `(?i)🇵🇭|菲律宾|马尼拉|Philippines|\bPH\b`},
	{Name: "🇮🇩 印尼节点", Pattern: `(?i)🇮🇩|印度尼西亚|印尼|雅加达|Indonesia|\bID\b`},
	{Name: "🇦🇪 阿联酋节点", Pattern: `(?i)🇦🇪|阿联酋|迪拜|Dubai|UAE|\bAE\b`},
}

func addAutoRegionGroupsToConfig(cfgText string, nodeNames []string) (string, []string, error) {
	providers := extractProviderNamesAll(cfgText)
	sort.Strings(providers)
	if len(providers) == 0 {
		return cfgText, nil, fmt.Errorf("当前没有可用的订阅源，请先添加订阅后再自动生成地区组")
	}
	existing := map[string]bool{}
	for _, g := range collectSectionItemNames(cfgText, "proxy-groups") {
		existing[g] = true
	}
	var added []string
	var blocks strings.Builder
	for _, spec := range globalRegionSpecs {
		if existing[spec.Name] {
			continue
		}
		re, err := regexp.Compile(spec.Pattern)
		if err != nil {
			continue
		}
		matched := false
		for _, nm := range nodeNames {
			if re.MatchString(nm) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		fmt.Fprintf(&blocks, "  - name: %q\n    type: select\n    use: %s\n    filter: %q\n",
			spec.Name, quoteYAMLList(providers), spec.Pattern)
		added = append(added, spec.Name)
	}
	if len(added) == 0 {
		return cfgText, nil, nil
	}
	merged, err := insertGroupBlocks(cfgText, blocks.String())
	if err != nil {
		return cfgText, nil, err
	}
	return syncCoreSelectorGroups(merged), added, nil
}

func handleGroupsAutoRegions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()

	// 收集当前所有已加载的真实节点名称
	nodeSet := map[string]bool{}
	if body, _, err := mihomoReq("GET", "/providers/proxies", nil); err == nil {
		var resp struct {
			Providers map[string]struct {
				Proxies []struct {
					Name string `json:"name"`
				} `json:"proxies"`
			} `json:"providers"`
		}
		if json.Unmarshal(body, &resp) == nil {
			for _, pv := range resp.Providers {
				for _, p := range pv.Proxies {
					if p.Name != "" {
						nodeSet[p.Name] = true
					}
				}
			}
		}
	}
	var nodeNames []string
	for nm := range nodeSet {
		nodeNames = append(nodeNames, nm)
	}
	if len(nodeNames) == 0 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "未扫描到任何订阅节点，请先添加并刷新订阅"})
		return
	}
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	updated, added, err := addAutoRegionGroupsToConfig(string(raw), nodeNames)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if len(added) == 0 {
		writeJSON(w, 200, map[string]any{"ok": true, "added": []string{}, "message": "当前节点对应的地区组已全部存在，无需重复创建"})
		return
	}
	if err := applyConfigWithRollback(updated); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "added": added, "message": fmt.Sprintf("已根据订阅节点自动生成 %d 个地区组", len(added))})
}

func deleteBusinessGroupFromConfig(cfgText, name string) (string, error) {
	name = strings.TrimSpace(name)
	if protectedGroups[name] {
		return "", fmt.Errorf("核心策略组 %q 不允许删除", name)
	}
	cfgText = strings.ReplaceAll(cfgText, "\r\n", "\n")
	lines := strings.Split(cfgText, "\n")
	gs, ge, rest := topLevelSectionRange(lines, "proxy-groups")
	if gs < 0 {
		return "", fmt.Errorf("策略组 %q 不存在", name)
	}
	if strings.HasPrefix(strings.TrimSpace(rest), "[") {
		joined, flowEnd := flowSectionText(lines, gs, ge, rest)
		inner, bracket, ok := flowInner(joined)
		if !ok || bracket != '[' {
			return "", fmt.Errorf("proxy-groups flow 写法无法解析，请先改为 block 写法")
		}
		var out []string
		out = append(out, lines[:gs]...)
		out = append(out, "proxy-groups:")
		found := false
		for _, item := range splitYAMLFlowItems(inner) {
			chunk := []string{"  - " + item}
			if n, _, _ := groupChunkName(chunk, 2); n == name {
				found = true
				continue
			}
			out = append(out, "  - "+item)
		}
		if !found {
			return "", fmt.Errorf("策略组 %q 不存在", name)
		}
		out = append(out, lines[flowEnd:ge]...)
		out = append(out, lines[ge:]...)
		return syncCoreSelectorGroups(strings.Join(out, "\n")), nil
	}
	childInd := sectionChildIndent(lines, gs, ge)
	if childInd < 0 {
		return "", fmt.Errorf("策略组 %q 不存在", name)
	}
	starts := splitGroupChunks(lines, gs, ge, childInd)
	var out []string
	out = append(out, lines[:gs+1]...)
	if len(starts) > 0 {
		out = append(out, lines[gs+1:starts[0]]...)
	}
	found := false
	for k, st := range starts {
		en := ge
		if k+1 < len(starts) {
			en = starts[k+1]
		}
		chunk := lines[st:en]
		if n, _, _ := groupChunkName(chunk, childInd); n == name {
			found = true
			continue
		}
		out = append(out, chunk...)
	}
	if !found {
		return "", fmt.Errorf("策略组 %q 不存在", name)
	}
	out = append(out, lines[ge:]...)
	return syncCoreSelectorGroups(strings.Join(out, "\n")), nil
}

func handleGroupAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	var body struct {
		Name    string   `json:"name"`
		Proxies []string `json:"proxies"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Name) == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "请填写策略组名称"})
		return
	}
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	updated, err := addBusinessGroupToConfig(string(raw), body.Name, body.Proxies)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := applyConfigWithRollback(updated); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true})
}

func handleGroupDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete && r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "DELETE/POST only"})
		return
	}
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	name := strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/mam/groups/"))
	if name == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "group name required"})
		return
	}
	if protectedGroups[name] {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "核心策略组不允许删除"})
		return
	}
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	updated, err := deleteBusinessGroupFromConfig(string(raw), name)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	// 指向已删组的规则回退到现存核心组/DIRECT（核心组可能已被用户删/改名）
	st := loadRulesState()
	fallbackTarget := resolveCoreGroupTargets(updated).Default
	reassigned := false
	for i := range st.Items {
		if st.Items[i].Target == name {
			st.Items[i].Target = fallbackTarget
			reassigned = true
		}
	}
	var prevStateBytes []byte
	hadPrevState := false
	if reassigned {
		if updated2, err := replaceRulesSectionInConfig(updated, st); err == nil {
			updated = updated2
		}
		rulesMu.Lock()
		var prevErr error
		prevStateBytes, prevErr = os.ReadFile(*rulesStatePath)
		hadPrevState = (prevErr == nil)
		saveErr := saveRulesStateFile(st)
		rulesMu.Unlock()
		if saveErr != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": saveErr.Error()})
			return
		}
	}
	if err := applyConfigWithRollback(updated); err != nil {
		if reassigned {
			rulesMu.Lock()
			if hadPrevState {
				_ = atomicWriteFile(*rulesStatePath, prevStateBytes, 0o600)
			} else {
				_ = os.Remove(*rulesStatePath)
			}
			rulesMu.Unlock()
		}
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "reassigned": reassigned})
}

func parseGitHubRepoSpec(rawInput, branchOverride string) (owner, repo, branch, subPath string, err error) {
	s := strings.TrimSpace(rawInput)
	s = strings.TrimSuffix(s, "/")
	s = strings.TrimSuffix(s, ".git")
	s = strings.TrimPrefix(s, "https://github.com/")
	s = strings.TrimPrefix(s, "http://github.com/")
	s = strings.TrimPrefix(s, "github.com/")
	parts := strings.Split(s, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", "", "", fmt.Errorf("请输入 owner/repo 或完整 GitHub 仓库地址（如 myuser/clash）")
	}
	owner, repo = parts[0], parts[1]
	if len(parts) >= 4 && (parts[2] == "tree" || parts[2] == "blob") {
		branch = parts[3]
		if len(parts) > 4 {
			subPath = strings.Join(parts[4:], "/")
		}
	}
	if strings.TrimSpace(branchOverride) != "" {
		branch = strings.TrimSpace(branchOverride)
	}
	return owner, repo, branch, subPath, nil
}

type RepoRuleCandidate struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Kind   string `json:"kind"`
	Format string `json:"format"`
	Key    string `json:"key"`
	URL    string `json:"url"`
}

func handleCustomRepoScan(w http.ResponseWriter, r *http.Request) {
	repoInput := strings.TrimSpace(r.URL.Query().Get("repo"))
	branchOverride := strings.TrimSpace(r.URL.Query().Get("branch"))
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))

	owner, repo, branch, subPath, err := parseGitHubRepoSpec(repoInput, branchOverride)
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}

	// Detect default branch if unspecified
	if branch == "" {
		if b, err := ghGetJSON(fmt.Sprintf("https://api.github.com/repos/%s/%s", owner, repo)); err == nil {
			var info struct {
				DefaultBranch string `json:"default_branch"`
			}
			if json.Unmarshal(b, &info) == nil && info.DefaultBranch != "" {
				branch = info.DefaultBranch
			}
		}
		if branch == "" {
			branch = "main"
		}
	}

	treeURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/git/trees/%s?recursive=1", owner, repo, url.PathEscape(branch))
	b, err := ghGetJSON(treeURL)
	if err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "拉取仓库目录失败（请确认仓库为公开仓库、分支名正确或网络可达）：" + err.Error()})
		return
	}
	var treeResp struct {
		Truncated bool `json:"truncated"`
		Tree      []struct {
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(b, &treeResp); err != nil {
		writeJSON(w, 502, map[string]any{"ok": false, "error": "解析 GitHub 目录树失败"})
		return
	}

	var items []RepoRuleCandidate
	for _, entry := range treeResp.Tree {
		if entry.Type != "blob" {
			continue
		}
		if subPath != "" && !strings.HasPrefix(entry.Path, subPath+"/") && entry.Path != subPath {
			continue
		}
		low := strings.ToLower(entry.Path)
		base := filepath.Base(entry.Path)
		if strings.HasPrefix(base, ".") || strings.EqualFold(base, "README.md") || strings.EqualFold(base, "LICENSE") {
			continue
		}
		var kind, format string
		switch {
		case strings.HasSuffix(low, ".mrs"):
			format = "mrs"
			if strings.Contains(low, "geoip") || strings.Contains(low, "ipcidr") || strings.Contains(low, "-ip.") {
				kind = "mrs_ipcidr"
			} else {
				kind = "mrs_domain"
			}
		case strings.HasSuffix(low, ".yaml") || strings.HasSuffix(low, ".yml"):
			format = "yaml"
			if strings.Contains(low, "ipcidr") || strings.Contains(low, "geoip") {
				kind = "yaml_ipcidr"
			} else if strings.Contains(low, "domain") && !strings.Contains(low, "classical") {
				kind = "yaml_domain"
			} else {
				kind = "yaml_classical"
			}
		case strings.HasSuffix(low, ".list") || strings.HasSuffix(low, ".txt"):
			format = "text"
			if strings.Contains(low, "ipcidr") || strings.Contains(low, "geoip") {
				kind = "yaml_ipcidr"
			} else {
				kind = "yaml_classical"
			}
		default:
			continue
		}

		if q != "" && !strings.Contains(low, q) {
			continue
		}
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		rawURL := fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", owner, repo, branch, entry.Path)
		key := sanitizeKey("repo-" + repo + "-" + stem)
		if len(key) > 32 {
			key = key[:32]
		}
		items = append(items, RepoRuleCandidate{
			Name:   stem,
			Path:   entry.Path,
			Kind:   kind,
			Format: format,
			Key:    key,
			URL:    rawURL,
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Path < items[j].Path })
	total := len(items)
	if len(items) > 120 {
		items = items[:120]
	}
	writeJSON(w, 200, map[string]any{
		"ok":        true,
		"repo":      owner + "/" + repo,
		"branch":    branch,
		"total":     total,
		"truncated": treeResp.Truncated,
		"items":     items,
	})
}
