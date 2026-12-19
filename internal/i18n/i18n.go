package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

//go:embed locales/*.json
var localeFS embed.FS

// 支持的语言。第一个是默认值。
const (
	ZhCN = "zh-CN"
	ZhTW = "zh-TW"
	En   = "en"
)

var supported = []string{ZhCN, ZhTW, En}

// CookieName 存用户语言选择，一年有效。
const CookieName = "lang"

type bundle map[string]string

var (
	tables  = map[string]bundle{}
	sortedK = []string{}
)

func init() {
	for _, lang := range supported {
		b := bundle{}
		raw, err := localeFS.ReadFile("locales/" + lang + ".json")
		if err != nil {
			panic(fmt.Sprintf("i18n: 读取语言包失败 %s: %v", lang, err))
		}
		if err := json.Unmarshal(raw, &b); err != nil {
			panic(fmt.Sprintf("i18n: 解析语言包失败 %s: %v", lang, err))
		}
		tables[lang] = b
	}
	// key 列表只用于开发期核对，排序保证输出稳定
	for k := range tables[ZhCN] {
		sortedK = append(sortedK, k)
	}
	sort.Strings(sortedK)
}

// Supported 返回支持的语言代码，第一个为默认语言。
func Supported() []string {
	out := make([]string, len(supported))
	copy(out, supported)
	return out
}

// Normalize 把任意输入收敛到受支持的语言代码，无法识别时回落默认语言。
func Normalize(lang string) string {
	lang = strings.TrimSpace(lang)
	for _, s := range supported {
		if strings.EqualFold(s, lang) {
			return s
		}
	}
	// 常见变体：zh-Hans / zh-CN / zh / zh-TW / zh-HK / en-US
	lower := strings.ToLower(lang)
	switch {
	case strings.HasPrefix(lower, "en"):
		return En
	case strings.HasPrefix(lower, "zh-hant"), strings.HasPrefix(lower, "zh-tw"), strings.HasPrefix(lower, "zh-hk"):
		return ZhTW
	case strings.HasPrefix(lower, "zh"):
		return ZhCN
	}
	return ZhCN
}

// LangFromRequest 先看 cookie，再看浏览器 Accept-Language，最后回落默认值。
func LangFromRequest(r *http.Request) string {
	if c, err := r.Cookie(CookieName); err == nil {
		return Normalize(c.Value)
	}
	if al := r.Header.Get("Accept-Language"); al != "" {
		return Normalize(pickAcceptLanguage(al))
	}
	return ZhCN
}

// pickAcceptLanguage 取 Accept-Language 里权重最高的一个语言标签。
func pickAcceptLanguage(header string) string {
	best, bestQ := "", -1.0
	for _, part := range strings.Split(header, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		tag, q := part, 1.0
		if i := strings.Index(part, ";"); i >= 0 {
			tag = strings.TrimSpace(part[:i])
			if j := strings.Index(part[i:], "q="); j >= 0 {
				fmt.Sscanf(part[i+j+2:], "%f", &q)
			}
		}
		if q > bestQ {
			best, bestQ = tag, q
		}
	}
	return best
}

// Translator 返回绑定到某个语言的查表函数。缺失 key 时回落默认语言，
// 再缺失就直接返回 key（方便开发时一眼看出漏翻的条目）。
func Translator(lang string) func(string) string {
	lang = Normalize(lang)
	table := tables[lang]
	def := tables[ZhCN]
	return func(key string) string {
		if v, ok := table[key]; ok && v != "" {
			return v
		}
		if v, ok := def[key]; ok && v != "" {
			return v
		}
		return key
	}
}

// DisplayName 返回语言的本地化名称（切换器列表里用）。
func DisplayName(lang string) string {
	switch Normalize(lang) {
	case ZhTW:
		return "繁體中文"
	case En:
		return "English"
	}
	return "简体中文"
}

// TranslatorF 是带 fmt.Sprintf 参数的版本，用于含 %d/%s 占位符的词条。
func TranslatorF(t func(string) string) func(string, ...any) string {
	return func(key string, args ...any) string {
		s := t(key)
		if len(args) == 0 {
			return s
		}
		return fmt.Sprintf(s, args...)
	}
}

// JSJSON 把全部词条导出成 JSON 对象字面量（前端 window.I18N 用）。
//
// 导出整张表而不是只导出 js.*：前端脚本里除了 js.* 也会引用
// profile.checked、art.toc 这类模板同款 key。只导 js.* 会让 __t 查不到、
// 把 key 字面量直接显示到页面上（签到按钮变成 "profile.checked" 就是这么来的）。
// 整张表约 20KB，gzip 后几 KB，代价可接受。
// 结果经过 JSON 编码，key/value 里的引号、反斜杠都已转义；再把 </ 转成 <\/，
// 防止词条里出现 </script> 提前闭合内联脚本块。
func JSJSON(lang string) string {
	table := tables[Normalize(lang)]
	if table == nil {
		table = tables[ZhCN]
	}
	b, err := json.Marshal(table)
	if err != nil {
		return "{}"
	}
	out := strings.ReplaceAll(string(b), "</", "<\\/")
	return out
}

// All 返回某个语言的全部词条（给导出/核对用）。
func All(lang string) map[string]string {
	out := map[string]string{}
	for k, v := range tables[Normalize(lang)] {
		out[k] = v
	}
	return out
}

// Keys 返回默认语言的全部 key（排序后）。
func Keys() []string {
	out := make([]string, len(sortedK))
	copy(out, sortedK)
	return out
}
