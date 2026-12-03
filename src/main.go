// ytdlp-server: fnOS 应用的后端（静态 Go 二进制）
//
// 职责：提供 Web 界面 + 调用同目录的 yt-dlp / ffmpeg / deno 下载并合并 YouTube 视频。
package main

import (
	"bufio"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web/index.html
var webFS embed.FS

var (
	flagPort    = flag.String("port", "8899", "listen port")
	flagData    = flag.String("data", "./data", "runtime data dir (TRIM_PKGVAR)")
	flagApp     = flag.String("app", ".", "app dir (TRIM_APPDEST)")
	flagDefault = flag.String("default-out", "", "default download dir")
	flagVersion = flag.String("version", "1.0.2", "app version")
)

const (
	stateIdle      = "idle"
	stateRunning   = "running"
	stateMerging   = "merging"
	stateDone      = "done"
	stateError     = "error"
	stateCancelled = "cancelled"
)

var videoExts = map[string]bool{
	".mp4": true, ".mkv": true, ".webm": true, ".mov": true,
	".flv": true, ".avi": true, ".ts": true, ".mp3": true, ".m4a": true,
}

type config struct {
	Outdir string `json:"outdir"`
	Proxy  string `json:"proxy"`
}

type job struct {
	mu       sync.Mutex
	state    string
	percent  float64
	line     string
	logs     []string
	file     string
	errMsg   string
	cookies  string // cookies file path in use
	started  time.Time
	finished time.Time
	cmd      *exec.Cmd
	cancel   bool
}

type server struct {
	appDir     string
	dataDir    string
	defaultOut string
	version    string
	cfgPath    string
	cookies    string // dataDir/cookies.txt

	mu  sync.Mutex
	cfg config
	j   *job

	roots []string
	tools map[string]string
	ytdlpVer string
	denoVer  string
}

// ---------------------------------------------------------------- helpers --

func findTool(appDir string, names ...string) string {
	var dirs []string
	dirs = append(dirs, filepath.Join(appDir, "server"), appDir)
	for _, d := range dirs {
		for _, n := range names {
			p := filepath.Join(d, n)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func toolVersion(path string, env []string, args ...string) string {
	if path == "" {
		return ""
	}
	cmd := exec.Command(path, args...)
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if f := strings.Fields(line); len(f) > 1 && f[0] == "deno" {
		return f[1]
	}
	return line
}
func (s *server) loadConfig() {
	s.cfg.Outdir = s.defaultOut
	b, err := os.ReadFile(s.cfgPath)
	if err != nil {
		return
	}
	var c config
	if json.Unmarshal(b, &c) == nil {
		if c.Outdir != "" {
			s.cfg.Outdir = c.Outdir
		}
		s.cfg.Proxy = c.Proxy
	}
}

func (s *server) saveConfig() error {
	b, _ := json.MarshalIndent(s.cfg, "", "  ")
	if err := os.MkdirAll(filepath.Dir(s.cfgPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.cfgPath, b, 0o644)
}

func (s *server) cookiesCount() int {
	b, err := os.ReadFile(s.cookies)
	if err != nil {
		return 0
	}
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		if strings.Contains(line, "youtube.com") {
			n++
		}
	}
	return n
}

func existsDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func cleanPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}

// ------------------------------------------------------------------- job ---

func (s *server) snapshot() map[string]any {
	s.j.mu.Lock()
	defer s.j.mu.Unlock()
	logs := make([]string, len(s.j.logs))
	copy(logs, s.j.logs)
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()

	var ckInfo string
	if n := s.cookiesCount(); n > 0 {
		ckInfo = fmt.Sprintf("已载入 %d 条 youtube cookie", n)
	} else {
		ckInfo = "未载入 cookies（公开视频可不填）"
	}
	return map[string]any{
		"state":      s.j.state,
		"percent":    s.j.percent,
		"line":       s.j.line,
		"log":        logs,
		"file":       s.j.file,
		"error":      s.j.errMsg,
		"outdir":     cfg.Outdir,
		"proxy":      cfg.Proxy,
		"hasCookies": s.cookiesCount() > 0,
		"cookiesInfo": ckInfo,
		"ytdlpVersion": s.ytdlpVer,
		"denoVersion":  s.denoVer,
		"defaultOut": s.defaultOut,
		"roots":      s.roots,
		"version":    s.version,
		"tools":      s.tools,
	}
}

func (s *server) appendLog(line string) {
	s.j.mu.Lock()
	defer s.j.mu.Unlock()
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return
	}
	s.j.logs = append(s.j.logs, line)
	if len(s.j.logs) > 400 {
		s.j.logs = s.j.logs[len(s.j.logs)-400:]
	}
	s.j.line = line
}

func (s *server) setState(st string) {
	s.j.mu.Lock()
	s.j.state = st
	s.j.mu.Unlock()
}

var (
	rePercent  = regexp.MustCompile(`\[download\]\s+([0-9]+(?:\.[0-9]+)?)%`)
	reDest     = regexp.MustCompile(`\[download\] Destination:\s*(.+)$`)
	reMerge    = regexp.MustCompile(`Merging formats into "(.+)"`)
	reFileLine = regexp.MustCompile(`(?:Destination|already downloaded):\s*(.+)$`)
)

var (
	reFormatErr = regexp.MustCompile(`(?i)(requested format is not available|only images are available|no video formats found)`)
	reCookieBad = regexp.MustCompile(`(?i)(no longer valid|rotated in the browser)`)
)

var errCancelled = errors.New("cancelled")

type attempt struct {
	label   string
	clients string
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "未找到"
	}
	return s
}

// baseEnv 为 yt-dlp 子进程准备环境：可写临时目录、PATH（含 deno/ffmpeg）。
func (s *server) baseEnv(tmpDir string) []string {
	env := os.Environ()
	env = append(env, "HOME="+s.dataDir, "TMPDIR="+tmpDir, "TMP="+tmpDir, "TEMP="+tmpDir)
	if d := filepath.Dir(s.tools["ffmpeg"]); d != "" {
		env = append(env, "PATH="+d+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	return env
}

func (s *server) buildArgs(req startReq, outdir, tmpDir, clients, proxy string) []string {
	format := "bv*+ba/b"
	if req.Format == "mp4" {
		format = "bv*[vcodec^=avc1]+ba[acodec^=mp4a]/b[ext=mp4]/b"
	}
	if req.Audio {
		format = "bestaudio/best"
	}

	args := []string{
		"--ignore-config",
		"--newline", "--no-playlist",
		"--retries", "10", "--fragment-retries", "10",
		"--concurrent-fragments", "4",
		"-f", format,
		"-o", filepath.Join(outdir, "%(title).150B [%(id)s].%(ext)s"),
	}
	if req.Audio {
		args = append([]string{"-x", "--audio-format", "mp3", "--audio-quality", "0"}, args...)
	}
	if d := filepath.Dir(s.tools["ffmpeg"]); d != "" {
		args = append(args, "--ffmpeg-location", d)
	}
	if deno := s.tools["deno"]; deno != "" {
		args = append(args, "--js-runtimes", "deno:"+deno)
	}
	// yt-dlp 退出时会把 cookie jar 写回文件，并可能丢掉部分条目；
	// 每次任务都复制一份工作副本，保护用户上传的原件。
	if s.cookiesCount() > 0 {
		work := filepath.Join(tmpDir, "cookies.work.txt")
		if b, err := os.ReadFile(s.cookies); err == nil && os.WriteFile(work, b, 0o600) == nil {
			args = append(args, "--cookies", work)
		}
	}
	if proxy != "" {
		args = append(args, "--proxy", proxy)
	}
	if clients != "" {
		args = append(args, "--extractor-args", clients)
	}
	return append(args, req.URL)
}

// runOnce 跑一次下载，实时把输出写进日志，返回本次的完整输出行。
func (s *server) runOnce(req startReq, outdir, tmpDir, clients, proxy string) ([]string, error) {
	args := s.buildArgs(req, outdir, tmpDir, clients, proxy)
	cmd := exec.Command(s.tools["yt-dlp"], args...)
	cmd.Dir = outdir
	cmd.Env = s.baseEnv(tmpDir)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	s.j.mu.Lock()
	s.j.cmd = cmd
	s.j.mu.Unlock()

	var lines []string
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		lines = append(lines, line)
		s.appendLog(line)
		if m := rePercent.FindStringSubmatch(line); m != nil {
			if v, perr := strconv.ParseFloat(m[1], 64); perr == nil {
				s.j.mu.Lock()
				s.j.percent = v
				s.j.mu.Unlock()
			}
		}
		if m := reMerge.FindStringSubmatch(line); m != nil {
			s.j.mu.Lock()
			s.j.state = stateMerging
			s.j.file = strings.TrimSpace(m[1])
			s.j.percent = 100
			s.j.mu.Unlock()
		}
		if m := reFileLine.FindStringSubmatch(line); m != nil {
			s.j.mu.Lock()
			s.j.file = strings.TrimSpace(m[1])
			s.j.mu.Unlock()
		}
	}

	err = cmd.Wait()
	s.j.mu.Lock()
	cancelled := s.j.cancel
	s.j.cmd = nil
	s.j.mu.Unlock()
	if cancelled {
		return lines, errCancelled
	}
	return lines, err
}

// describeFormats 运行 -F，把格式表附到日志里，方便不登 SSH 也能判断原因。
func (s *server) describeFormats(req startReq, tmpDir, proxy string) []string {
	if s.tools["yt-dlp"] == "" {
		return []string{"（服务端缺少 yt-dlp）"}
	}
	args := []string{"--ignore-config", "-F", "--no-playlist"}
	if d := filepath.Dir(s.tools["ffmpeg"]); d != "" {
		args = append(args, "--ffmpeg-location", d)
	}
	if deno := s.tools["deno"]; deno != "" {
		args = append(args, "--js-runtimes", "deno:"+deno)
	}
	if s.cookiesCount() > 0 {
		work := filepath.Join(tmpDir, "cookies.work.txt")
		if _, err := os.Stat(work); err == nil {
			args = append(args, "--cookies", work)
		}
	}
	if proxy != "" {
		args = append(args, "--proxy", proxy)
	}
	args = append(args, req.URL)

	cmd := exec.Command(s.tools["yt-dlp"], args...)
	cmd.Env = s.baseEnv(tmpDir)
	out, _ := cmd.CombinedOutput()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) > 60 {
		lines = lines[len(lines)-60:]
	}
	return lines
}

func (s *server) failMsg(msg string) {
	s.j.mu.Lock()
	s.j.state = stateError
	s.j.errMsg = msg
	s.j.mu.Unlock()
	s.appendLog("✘ " + msg)
}

func (s *server) finishSuccess(outdir string) {
	s.j.mu.Lock()
	needScan := s.j.file == "" || !fileExists(s.j.file)
	s.j.mu.Unlock()
	if needScan {
		if f := newestFile(outdir); f != "" {
			s.j.mu.Lock()
			s.j.file = f
			s.j.mu.Unlock()
		}
	}
	s.j.mu.Lock()
	s.j.percent = 100
	s.j.state = stateDone
	s.j.finished = time.Now()
	file := s.j.file
	s.j.mu.Unlock()
	s.appendLog("✔ 下载完成：" + file)
}

func (s *server) runJob(req startReq) {
	s.j.mu.Lock()
	if s.j.state == stateRunning || s.j.state == stateMerging {
		s.j.mu.Unlock()
		return
	}
	outdir := cleanPath(req.Outdir)
	s.mu.Lock()
	if outdir == "" {
		outdir = s.cfg.Outdir
	}
	proxy := s.cfg.Proxy
	s.mu.Unlock()
	if outdir == "" {
		outdir = s.defaultOut
	}
	_ = os.MkdirAll(outdir, 0o755)
	tmpDir := filepath.Join(s.dataDir, "tmp")
	_ = os.MkdirAll(tmpDir, 0o755)

	s.j.state = stateRunning
	s.j.percent = 0
	s.j.file = ""
	s.j.errMsg = ""
	s.j.logs = nil
	s.j.cancel = false
	s.j.started = time.Now()
	s.j.mu.Unlock()

	s.appendLog(fmt.Sprintf("yt-dlp %s · deno %s", orDash(s.ytdlpVer), orDash(s.denoVer)))
	if n := s.cookiesCount(); n > 0 {
		s.appendLog(fmt.Sprintf("cookies：%d 条（已启用）", n))
	} else {
		s.appendLog("cookies：未启用")
	}
	s.appendLog(fmt.Sprintf("开始：%s", req.URL))
	s.appendLog(fmt.Sprintf("保存到：%s", outdir))

	attempts := []attempt{
		{"默认客户端", ""},
		{"web_safari（HLS）", "youtube:player_client=web_safari"},
		{"default,tv", "youtube:player_client=default,tv"},
	}

	for i, at := range attempts {
		if i > 0 {
			s.appendLog(fmt.Sprintf("未取到可下载格式，换用 %s 重试（%d/%d）…", at.label, i+1, len(attempts)))
			s.j.mu.Lock()
			s.j.state = stateRunning
			s.j.percent = 0
			s.j.mu.Unlock()
		}
		out, err := s.runOnce(req, outdir, tmpDir, at.clients, proxy)
		if err == errCancelled {
			s.setState(stateCancelled)
			s.appendLog("已取消")
			return
		}
		if err == nil {
			s.finishSuccess(outdir)
			return
		}

		joined := strings.Join(out, "\n")
		if reCookieBad.MatchString(joined) {
			s.failMsg("cookies 已失效：YouTube 判定这份导出的会话已被浏览器轮换。请用无痕窗口重新导出 cookies.txt 后再上传（导出后立刻关闭无痕窗口）。")
			return
		}
		if isBotCheck(joined) {
			s.fail(err)
			return
		}
		if !reFormatErr.MatchString(joined) {
			s.fail(err)
			return
		}
	}

	s.appendLog("三个客户端都没取到可下载的视频格式，下面是 -F 诊断输出：")
	for _, line := range s.describeFormats(req, tmpDir, proxy) {
		s.appendLog(line)
	}
	s.failMsg("无法获取可下载格式：该视频可能只提供 SABR/DRM 流，或当前账号无权限（会员/地区限制）。日志末尾附了 -F 结果。")
}


func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func newestFile(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	type cand struct {
		path string
		mod  time.Time
	}
	var cands []cand
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if !videoExts[ext] {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		cands = append(cands, cand{filepath.Join(dir, e.Name()), info.ModTime()})
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].mod.After(cands[j].mod) })
	if len(cands) == 0 {
		return ""
	}
	return cands[0].path
}

func (s *server) fail(err error) {
	msg := err.Error()
	if isBotCheck(msg) {
		msg = "YouTube 要求人机校验：请在页面里上传已登录 YouTube 的 cookies.txt 后重试。"
	}
	s.j.mu.Lock()
	s.j.state = stateError
	s.j.errMsg = msg
	s.j.mu.Unlock()
	s.appendLog("✘ " + msg)
}

func isBotCheck(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "sign in to confirm") || strings.Contains(m, "not a bot")
}

// ------------------------------------------------------------------ http ---

type startReq struct {
	URL    string `json:"url"`
	Outdir string `json:"outdir"`
	Format string `json:"format"`
	Audio  bool   `json:"audio"`
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func (s *server) handleIndex(w http.ResponseWriter, _ *http.Request) {
	b, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "ui not found", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

func (s *server) handleStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req startReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "bad json", 400)
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	if !strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://") {
		http.Error(w, "URL 必须以 http:// 或 https:// 开头", 400)
		return
	}
	s.j.mu.Lock()
	busy := s.j.state == stateRunning || s.j.state == stateMerging
	s.j.mu.Unlock()
	if busy {
		http.Error(w, "已有任务在运行", 409)
		return
	}
	if s.tools["yt-dlp"] == "" {
		http.Error(w, "服务端缺少 yt-dlp，请重新安装应用", 500)
		return
	}
	s.mu.Lock()
	if req.Outdir = cleanPath(req.Outdir); req.Outdir != "" {
		s.cfg.Outdir = req.Outdir
		_ = s.saveConfig()
	}
	s.mu.Unlock()
	go s.runJob(req)
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handleCancel(w http.ResponseWriter, _ *http.Request) {
	s.j.mu.Lock()
	cmd := s.j.cmd
	s.j.cancel = true
	s.j.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	writeJSON(w, map[string]any{"ok": true})
}

func (s *server) handleCookies(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		b, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err != nil {
			http.Error(w, "read error", 400)
			return
		}
		text := string(b)
		if !strings.Contains(text, "youtube.com") {
			http.Error(w, "文件里没有 youtube.com 的 cookie，请确认是 Netscape 格式导出文件", 400)
			return
		}
		if err := os.MkdirAll(s.dataDir, 0o755); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		if err := os.WriteFile(s.cookies, b, 0o600); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "count": s.cookiesCount()})
	case http.MethodDelete:
		_ = os.Remove(s.cookies)
		writeJSON(w, map[string]any{"ok": true})
	default:
		http.Error(w, "method not allowed", 405)
	}
}

func (s *server) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var c config
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&c); err != nil {
			http.Error(w, "bad json", 400)
			return
		}
		s.mu.Lock()
		if c.Outdir != "" {
			s.cfg.Outdir = cleanPath(c.Outdir)
		}
		s.cfg.Proxy = strings.TrimSpace(c.Proxy)
		err := s.saveConfig()
		s.mu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	writeJSON(w, s.cfg)
}

type dirEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (s *server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	reqPath := cleanPath(r.URL.Query().Get("path"))
	if reqPath == "" && len(s.roots) > 0 {
		reqPath = s.roots[0]
	}
	if reqPath == "" {
		reqPath = "/"
	}
	if !existsDir(reqPath) {
		http.Error(w, "目录不存在", 400)
		return
	}
	entries, err := os.ReadDir(reqPath)
	if err != nil {
		http.Error(w, err.Error(), 403)
		return
	}
	dirs := make([]dirEntry, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dirs = append(dirs, dirEntry{Name: e.Name(), Path: filepath.Join(reqPath, e.Name())})
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i].Name < dirs[j].Name })
	parent := filepath.Dir(reqPath)
	if parent == reqPath {
		parent = ""
	}
	writeJSON(w, map[string]any{"path": reqPath, "parent": parent, "dirs": dirs, "roots": s.roots})
}

// handleDiagnose 跑一次 -F，把格式表返回给前端，省掉登 SSH。
func (s *server) handleDiagnose(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", 405)
		return
	}
	var req startReq
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "bad json", 400)
		return
	}
	if !strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://") {
		http.Error(w, "URL 必须以 http:// 或 https:// 开头", 400)
		return
	}
	tmpDir := filepath.Join(s.dataDir, "tmp")
	_ = os.MkdirAll(tmpDir, 0o755)
	s.mu.Lock()
	proxy := s.cfg.Proxy
	s.mu.Unlock()

	lines := s.describeFormats(req, tmpDir, proxy)
	head := []string{fmt.Sprintf("yt-dlp %s · deno %s", orDash(s.ytdlpVer), orDash(s.denoVer))}
	head = append(head, lines...)
	writeJSON(w, map[string]any{"text": strings.Join(head, "\n")})
}
func (s *server) handleState(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, s.snapshot())
}

func main() {
	flag.Parse()
	dataDir, _ := filepath.Abs(*flagData)
	appDir, _ := filepath.Abs(*flagApp)
	_ = os.MkdirAll(filepath.Join(dataDir, "tmp"), 0o755)

	s := &server{
		appDir:  appDir,
		dataDir: dataDir,
		version: *flagVersion,
		cfgPath: filepath.Join(dataDir, "config.json"),
		cookies: filepath.Join(dataDir, "cookies.txt"),
		j:       &job{state: stateIdle},
	}
	s.tools = map[string]string{
		"yt-dlp": findTool(appDir, "yt-dlp", "yt-dlp_linux", "yt-dlp.exe"),
		"ffmpeg": findTool(appDir, "ffmpeg", "ffmpeg.exe"),
		"deno":   findTool(appDir, "deno", "deno.exe"),
	}
	verEnv := s.baseEnv(filepath.Join(dataDir, "tmp"))
	s.ytdlpVer = toolVersion(s.tools["yt-dlp"], verEnv, "--version")
	s.denoVer = toolVersion(s.tools["deno"], verEnv, "--version")

	// 下载目录候选：数据共享目录 > 应用数据目录
	var roots []string
	for _, p := range strings.Split(os.Getenv("TRIM_DATA_SHARE_PATHS"), ":") {
		if p = strings.TrimSpace(p); p != "" && existsDir(p) {
			roots = append(roots, p)
		}
	}
	if d := filepath.Join(dataDir, "downloads"); existsDir(d) || os.MkdirAll(d, 0o755) == nil {
		roots = append(roots, d)
	}
	s.roots = roots

	if *flagDefault != "" {
		s.defaultOut = *flagDefault
	} else if len(roots) > 0 {
		s.defaultOut = filepath.Join(roots[0], "yt-dlp")
	} else {
		s.defaultOut = filepath.Join(dataDir, "downloads")
	}
	_ = os.MkdirAll(s.defaultOut, 0o755)
	s.loadConfig()

	if s.tools["yt-dlp"] == "" {
		log.Printf("警告：没有找到 yt-dlp，下载功能不可用")
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/start", s.handleStart)
	mux.HandleFunc("/api/cancel", s.handleCancel)
	mux.HandleFunc("/api/cookies", s.handleCookies)
	mux.HandleFunc("/api/config", s.handleConfig)
	mux.HandleFunc("/api/browse", s.handleBrowse)
	mux.HandleFunc("/api/diagnose", s.handleDiagnose)

	addr := net.JoinHostPort("", *flagPort)
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	go func() {
		log.Printf("ytdlp-server %s listening on %s (app=%s data=%s)", s.version, addr, appDir, dataDir)
		log.Printf("tools: yt-dlp=%q ffmpeg=%q deno=%q", s.tools["yt-dlp"], s.tools["ffmpeg"], s.tools["deno"])
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	s.j.mu.Lock()
	if s.j.cmd != nil && s.j.cmd.Process != nil {
		_ = s.j.cmd.Process.Kill()
	}
	s.j.mu.Unlock()
	_ = srv.Close()
}
