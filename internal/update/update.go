package update

// 版本检查：软件自己识别是不是最新版。
//
// 并行查询两个代码仓库，取最新版本号与当前版本比较：
//   - Gitee : https://gitee.com/kaysarsoft/LanCast
//   - GitHub: https://github.com/kaysarsoft/LanCast
//
// 每个来源先查最新 Release（tag_name），仓库还没有 Release 时退回 Tags 列表，
// 取其中最高的合法版本号。任一来源可访问即视为检查成功；
// 两个仓库都还没发布任何 Release/Tag 时，结果为“已是最新”（没有可比对的更新版本）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// GiteeRepo / GitHubRepo 是项目仓库地址。
	GiteeRepo  = "https://gitee.com/kaysarsoft/LanCast"
	GitHubRepo = "https://github.com/kaysarsoft/LanCast"

	giteeAPI  = "https://gitee.com/api/v5/repos/kaysarsoft/LanCast"
	githubAPI = "https://api.github.com/repos/kaysarsoft/LanCast"

	// CheckInterval 是后台自动检查版本的间隔。
	CheckInterval = 6 * time.Hour
	// checkTimeout 是一次检查的总超时（Gitee 与 GitHub 并行查询）。
	checkTimeout = 6 * time.Second
)

// Info 是一次版本检查的结果（后台 /api/admin/update 与 /api/v1/info 使用）。
type Info struct {
	Current    string `json:"current"`               // 当前运行版本
	Latest     string `json:"latest,omitempty"`      // 仓库最新版本（仓库未发布版本时为空）
	HasUpdate  bool   `json:"has_update"`            // 是否有比当前更新的版本
	Checked    bool   `json:"checked"`               // 是否成功完成检查（所有来源都失败时为 false）
	CheckedAt  string `json:"checked_at,omitempty"`  // 最近一次检查时间
	Error      string `json:"error,omitempty"`       // 检查失败原因（至少一个来源成功时不设置）
	ReleaseURL string `json:"release_url,omitempty"` // 最新版本的发布页
	Source     string `json:"source,omitempty"`      // 最新版本来源：gitee / github
	GiteeURL   string `json:"gitee_url"`
	GitHubURL  string `json:"github_url"`
	Interval   int    `json:"interval_seconds"` // 自动检查间隔（秒）
}

var (
	stateMu sync.RWMutex // 保护 cur
	checkMu sync.Mutex   // 串行化联网检查
	cur     Info
	started bool

	client = &http.Client{Timeout: checkTimeout}
)

// Get 返回当前版本与最近一次检查结果（不联网）。
func Get(current string) Info {
	stateMu.RLock()
	info := cur
	stateMu.RUnlock()
	info.Current = current
	info.GiteeURL = GiteeRepo
	info.GitHubURL = GitHubRepo
	info.Interval = int(CheckInterval / time.Second)
	return info
}

// Start 启动后台自动检查：启动后立即检查一次，之后每 CheckInterval 检查一次。
// 重复调用只会生效一次。
func Start(current string) {
	stateMu.Lock()
	if started {
		stateMu.Unlock()
		return
	}
	started = true
	stateMu.Unlock()

	go func() {
		logResult(Check(current))
		t := time.NewTicker(CheckInterval)
		defer t.Stop()
		for range t.C {
			logResult(Check(current))
		}
	}()
}

// Check 立即联网检查一次最新版本并更新缓存结果。
func Check(current string) Info {
	checkMu.Lock()
	defer checkMu.Unlock()

	info := fetchAll(current)
	info.Current = current
	info.GiteeURL = GiteeRepo
	info.GitHubURL = GitHubRepo
	info.Interval = int(CheckInterval / time.Second)

	stateMu.Lock()
	cur = info
	stateMu.Unlock()
	return info
}

func logResult(info Info) {
	switch {
	case info.Error != "":
		log.Printf("版本检查失败（当前 v%s）: %s", info.Current, info.Error)
	case info.HasUpdate && info.Latest != "":
		log.Printf("发现新版本 v%s（当前 v%s，来源 %s）: %s", info.Latest, info.Current, labelOf(info.Source), info.ReleaseURL)
	case info.Latest != "":
		log.Printf("当前已是最新版本 v%s（仓库最新 v%s）", info.Current, info.Latest)
	default:
		log.Printf("当前版本 v%s，仓库暂未发布 Release/Tag", info.Current)
	}
}

type sourceResult struct {
	source  string // gitee / github
	label   string // Gitee / GitHub
	version string // 规范化后的版本号（如 1.2.0），没有找到时为空
	url     string // 发布页
	ok      bool   // 该来源是否至少有一个接口正常响应
	err     string
}

func fetchAll(current string) Info {
	ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
	defer cancel()

	ch := make(chan sourceResult, 2)
	go func() {
		ch <- fetchSource(ctx, "gitee", "Gitee", giteeAPI, GiteeRepo, nil)
	}()
	go func() {
		ch <- fetchSource(ctx, "github", "GitHub", githubAPI, GitHubRepo,
			map[string]string{"Accept": "application/vnd.github+json", "X-GitHub-Api-Version": "2022-11-28"})
	}()

	var info Info
	var errs []string
	okCount := 0
	for i := 0; i < 2; i++ {
		r := <-ch
		if r.ok {
			okCount++
		} else if r.err != "" {
			errs = append(errs, r.err)
		}
		if r.version != "" && (info.Latest == "" || compareVersions(r.version, info.Latest) > 0) {
			info.Latest = r.version
			info.Source = r.source
			info.ReleaseURL = r.url
		}
	}

	info.CheckedAt = time.Now().Format("2006-01-02 15:04:05")
	if okCount == 0 {
		// 两个来源都失败：保留失败原因，Checked 保持 false
		info.Error = strings.Join(errs, "；")
		if info.Error == "" {
			info.Error = "无法连接 Gitee / GitHub"
		}
		return info
	}
	info.Checked = true
	if info.Latest != "" {
		curVer, _ := parseVersion(current)
		info.HasUpdate = compareVersions(info.Latest, curVer) > 0
	}
	return info
}

func fetchSource(ctx context.Context, source, label, apiBase, repoURL string, headers map[string]string) sourceResult {
	res := sourceResult{source: source, label: label}

	// 1) 最新 Release
	code, body, err := getJSON(ctx, apiBase+"/releases/latest", headers)
	switch {
	case err != nil:
		res.err = label + " 请求失败: " + shortErr(err)
	case code == http.StatusOK:
		res.ok = true
		var rel struct {
			TagName string `json:"tag_name"`
			HTMLURL string `json:"html_url"`
		}
		if json.Unmarshal(body, &rel) == nil {
			tag := strings.TrimSpace(rel.TagName)
			if v, ok := parseVersion(tag); ok {
				res.version = v
				res.url = strings.TrimSpace(rel.HTMLURL)
				if res.url == "" && tag != "" {
					res.url = repoURL + "/releases/tag/" + url.PathEscape(tag)
				}
				return res
			}
		}
	case code == http.StatusNotFound:
		// 仓库还没有发布 Release，继续尝试 Tags
		res.ok = true
	default:
		res.err = fmt.Sprintf("%s 返回 HTTP %d", label, code)
	}

	// 2) Tags：取最高的合法版本号
	code, body, err = getJSON(ctx, apiBase+"/tags", headers)
	switch {
	case err != nil:
		if res.err == "" {
			res.err = label + " 请求失败: " + shortErr(err)
		}
	case code == http.StatusOK:
		var tags []struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(body, &tags) == nil {
			res.ok = true
			best := ""
			for _, t := range tags {
				if v, ok := parseVersion(t.Name); ok && (best == "" || compareVersions(v, best) > 0) {
					best = v
				}
			}
			if best != "" && (res.version == "" || compareVersions(best, res.version) > 0) {
				res.version = best
				res.url = repoURL + "/releases"
			}
		}
	default:
		if res.err == "" {
			res.err = fmt.Sprintf("%s 返回 HTTP %d", label, code)
		}
	}
	return res
}

func getJSON(ctx context.Context, rawURL string, headers map[string]string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "LanCast")
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, body, nil
}

// parseVersion 把 "v1.2.3" / "1.2" / "1.2.3-rc1" 之类的标签规范化为 "主.次.修订"。
func parseVersion(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	if s[0] == 'v' || s[0] == 'V' {
		s = s[1:]
	}
	// 去掉预发布/构建后缀，只比较数字部分
	if i := strings.IndexAny(s, "-+_ "); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return "", false
	}
	var nums [3]int
	for i, p := range parts {
		if p == "" {
			return "", false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return "", false
		}
		nums[i] = n
	}
	return fmt.Sprintf("%d.%d.%d", nums[0], nums[1], nums[2]), true
}

func versionParts(v string) [3]int {
	var p [3]int
	for i, s := range strings.SplitN(v, ".", 3) {
		if i >= 3 {
			break
		}
		n, _ := strconv.Atoi(s)
		p[i] = n
	}
	return p
}

// compareVersions 比较两个规范化版本号（1.2.0 形式）：a>b 返回 1，a<b 返回 -1，相等返回 0。
func compareVersions(a, b string) int {
	pa, pb := versionParts(a), versionParts(b)
	for i := range pa {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}

func labelOf(source string) string {
	if source == "github" {
		return "GitHub"
	}
	return "Gitee"
}

func shortErr(err error) string {
	var timeout interface{ Timeout() bool }
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return "请求超时"
	}
	msg := err.Error()
	if len(msg) > 140 {
		msg = msg[:140] + "…"
	}
	return msg
}
