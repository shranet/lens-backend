// Package agentapi — backend va agent orasidagi sörov/javob turlari va mijoz (unix socket ustida HTTP/JSON).
//
// Agent — serverga SSH kaliti, docker socket va proyektlar papkasi bor yagona jarayon. Backend unga faqat şu
// paketdagi qat'iy sörovlarni yuboradi; agent har birini özi yana tekşiradi.
package agentapi

import "time"

// Xato kodlari (MCP va panel javobi, audit).
const (
	CodeNotConfigured     = "not_configured"
	CodeConfigInvalid     = "config_invalid"
	CodeServerUnverified  = "server_unverified"
	CodeScriptsMissing    = "scripts_missing"
	CodeChanged           = "changed"
	CodeServerUnreachable = "server_unreachable"
	CodeServerNoRoot      = "server_no_root"
	CodePGDown            = "pg_down"
	CodeRoleMissing       = "role_missing"
	CodeRejected          = "rejected"
	CodeNotDeployed       = "not_deployed"
	CodeSourceMissing     = "source_missing"
	CodeAppNotFound       = "app_not_found"
	CodeBusy              = "busy"
	CodeNoDevbox          = "no_devbox"
	CodeInternal          = "internal"
	CodeAgentDown         = "agent_down"
	CodeNotFound          = "not_found"
)

// Failure — agentning tuşunarli xatosi (Message — userga/AI ga körsatiladi, sir va IP siz).
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (f *Failure) Error() string { return f.Message }

// FoldersResult — proyektlar papkasidagi papkalar.
type FoldersResult struct {
	Folders []string `json:"folders"`
}

// InfoRequest — bitta proyekt haqida.
type InfoRequest struct {
	Folder string `json:"folder"`
}

// Server — admin qöşgan server (slens bazasidan). HostKey — tasdiqlangan host kalitlari, har qatorda "tur base64";
// böş bölsa agent serverga ulanmaydi (server_unverified).
type Server struct {
	Name    string `json:"name"`
	Host    string `json:"host"`
	Port    int    `json:"port"`
	HostKey string `json:"host_key"`
}

// Conf — docs repodagi fayl (commit qilingan holati).
type Conf struct {
	Present bool   `json:"present"`
	Path    string `json:"path,omitempty"`
	Text    string `json:"text,omitempty"`
	SHA     string `json:"sha,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ProjectInfo — proyekt papkasidan öqilgan hamma narsa.
type ProjectInfo struct {
	Folder   string   `json:"folder"`
	DocsRepo string   `json:"docs_repo"`
	Repos    []string `json:"repos"`
	DBConf   Conf     `json:"db_conf"`
	DBs      []string `json:"dbs"`
	LogConf  Conf     `json:"log_conf"`
	// LogProject — log-read.conf dagi project (serverda /opt/<nom>).
	LogProject string `json:"log_project"`
	// DeployName — docs repodagi deploy/deploy.json project.name (böş — yöq).
	DeployName string `json:"deploy_name"`
	Devbox     Conf   `json:"devbox"`
	// AskIgnore — docs repo dagi .slensignore (tahlilçi nusxasiga kirmaydigan fayllar).
	AskIgnore Conf `json:"ask_ignore"`
}

// DB sörov turlari.
const (
	DBKindList   = "list"
	DBKindSchema = "schema"
	DBKindQuery  = "query"
)

// DBRequest — prod bazaga bitta sörov. Conf — admin qöllagan db-read.conf matni (db_applied dan; git dagi emas),
// Folder — faqat log uçun.
type DBRequest struct {
	Server Server `json:"server"`
	Folder string `json:"folder"`
	Conf   string `json:"conf"`
	Kind   string `json:"kind"`
	DB     string `json:"db,omitempty"`
	SQL    string `json:"sql,omitempty"`
}

// DBResult — natija (qatorlar matn körinişida, NULL — "NULL").
type DBResult struct {
	Columns   []string   `json:"columns"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated"`
	Databases []string   `json:"databases,omitempty"`
	Millis    int64      `json:"ms"`
}

// ApplyRequest — serverda deploy_readonly rol va ruxsatlarini örnatiş. Folder ning db-read.conf i git HEAD dan, SHA —
// admin körgan matnniki (farq qilsa — changed). Others — şu serverdagi boşqa proyektlarning qöllangan matnlari:
// ularning qoidalari ham birlaştiriladi (rol server başiga bitta).
type ApplyRequest struct {
	Server Server        `json:"server"`
	Folder string        `json:"folder"`
	SHA    string        `json:"sha"`
	Others []AppliedConf `json:"others"`
}

// AppliedConf — boşqa proyektning qöllangan db-read.conf matni.
type AppliedConf struct {
	Folder string `json:"folder"`
	Text   string `json:"text"`
}

// ApplyResult — skript çiqişi (operator uçun).
type ApplyResult struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
	// SHA, Text — qöllangan db-read.conf (Folder niki): backend db_applied ga yozadi.
	SHA  string `json:"sha"`
	Text string `json:"text"`
}

// Log manbalari.
var LogSources = []string{"overview", "app", "nginx-access", "nginx-error", "postgres", "pg-stats", "redis"}

// LogSourceGraylog — Graylog (log-read.conf dagi graylog qatorlari); boşqa manbalar bilan birga söralmaydi.
const LogSourceGraylog = "graylog"

// LogsRequest — prod loglar.
type LogsRequest struct {
	Folder string `json:"folder"`
	// Project — admin qöllagan log-read.conf dagi project (backend log_applied dan qöyadi; git dagi emas).
	Project string   `json:"project"`
	Server  Server   `json:"server"`
	Sources []string `json:"sources"`
	App     string   `json:"app,omitempty"`
	Since   string   `json:"since,omitempty"`
	Lines   int      `json:"lines,omitempty"`
	Grep    string   `json:"grep,omitempty"`
	FullPII bool     `json:"full_pii,omitempty"`
	// Graylog: Conf — admin qöllagan log-read.conf matni (log_applied dan; git dagi emas); Query — Lucene sörovi;
	// From/To — RFC 3339 (Since örniga); Fields — qaytadigan maydonlar; GroupBy — maydon böyiça son.
	Conf    string   `json:"conf,omitempty"`
	Query   string   `json:"query,omitempty"`
	From    string   `json:"from,omitempty"`
	To      string   `json:"to,omitempty"`
	Fields  []string `json:"fields,omitempty"`
	GroupBy string   `json:"group_by,omitempty"`
}

// LogSection — bitta manba.
type LogSection struct {
	Source    string `json:"source"`
	Status    string `json:"status"`
	Content   string `json:"content"`
	Truncated bool   `json:"truncated,omitempty"`
}

// LogsResult — hamma manbalar.
type LogsResult struct {
	Sections []LogSection `json:"sections"`
	Millis   int64        `json:"ms"`
}

// Dev konteyner holatlari.
const (
	DevNone     = "none"
	DevBuilding = "building"
	DevStopped  = "stopped"
	DevRunning  = "running"
	DevError    = "error"
)

// DevRequest — bitta (user, proyekt) konteyneri.
type DevRequest struct {
	User   string `json:"user"`
	Folder string `json:"folder"`
}

// DevStatus — konteyner holati.
type DevStatus struct {
	User            string     `json:"user"`
	Folder          string     `json:"folder"`
	State           string     `json:"state"`
	IDEURL          string     `json:"ide_url,omitempty"`
	IDEWorkspaceURL string     `json:"ide_workspace_url,omitempty"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	LastActiveAt    *time.Time `json:"last_active_at,omitempty"`
	// StopAt — ulanişsiz qolsa avtomatik töxtaydigan vaqt (faqat running; tekşiruv har 5 daqiqada).
	StopAt  *time.Time `json:"stop_at,omitempty"`
	Image   string     `json:"image,omitempty"`
	Error   string     `json:"error,omitempty"`
	LogTail string     `json:"log_tail,omitempty"`
}

// DevList — hamma konteynerlar (admin).
type DevList struct {
	Items []DevStatus `json:"items"`
}

// Health — agentning öz tekşiruvlari (admin «Tizim holati» sahifasi).
type Health struct {
	Checks []Check `json:"checks"`
}

// Check — bitta tekşiruv: nima, natija va tuşuntiriş (owner uçun, nima qiliş kerakligi bilan).
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// ScanRequest — serverning host kalitlarini öqiş (ssh-keyscan).
type ScanRequest struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// HostKey — bitta host kaliti (Key — base64).
type HostKey struct {
	Type        string `json:"type"`
	Key         string `json:"key"`
	Fingerprint string `json:"fingerprint"`
}

// ScanResult — ssh-keyscan natijasi.
type ScanResult struct {
	Keys []HostKey `json:"keys"`
	// Via — ~/.ssh/config dagi ProxyJump/ProxyCommand (bölsa kalitlar şu orqali olingan).
	Via string `json:"via,omitempty"`
}

// ServerRequest — bitta serverda amal (tekşiriş).
type ServerRequest struct {
	Server Server `json:"server"`
}

// CheckResult — cmd_server_check çiqişi.
type CheckResult struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
}

// Skript holatlari (scripts papkasi va agentdagi namuna).
const (
	ScriptOK      = "ok"
	ScriptDiffers = "differs"
	ScriptMissing = "missing"
	ScriptExtra   = "extra"
)

// ScriptFile — bitta skript fayli: Role — nima uçun kerak (qisqa); Diff — namuna → papka (unified diff, differs da).
type ScriptFile struct {
	Name   string `json:"name"`
	Role   string `json:"role"`
	Status string `json:"status"`
	Diff   string `json:"diff"`
}

// ScriptDetail — bitta fayl körib çiqiş uçun: Installed — papkadagi (owner örnatgan), Reference — agentdagi namuna;
// yöq tomoni null.
type ScriptDetail struct {
	Name      string  `json:"name"`
	Role      string  `json:"role"`
	Status    string  `json:"status"`
	Installed *string `json:"installed"`
	Reference *string `json:"reference"`
	Diff      string  `json:"diff"`
}

// Scripts — owner nazoratidagi skriptlar papkasi va agentdagi namunadan farqi.
type Scripts struct {
	Dir   string       `json:"dir"`
	Files []ScriptFile `json:"files"`
}

// AskRequest — tahlilçiga savol (proyekt papkasining filtrlangan nusxasi böyiça).
type AskRequest struct {
	Folder   string `json:"folder"`
	Question string `json:"question"`
}

// AskResult — tozalangan javob (kod yöq) va sarf.
type AskResult struct {
	Answer     string  `json:"answer"`
	CostUSD    float64 `json:"cost_usd"`
	Turns      int     `json:"turns"`
	DurationMS int64   `json:"duration_ms"`
	Files      int     `json:"files"`
}

// AskFilesRequest — nusxaga nima kirişi (Ignore — tekşiriladigan yangi .slensignore; nil — git dagisi).
type AskFilesRequest struct {
	Folder string  `json:"folder"`
	Ignore *string `json:"ignore,omitempty"`
}

// AskFilesResult — .slensignore tekşiruvi.
type AskFilesResult struct {
	Path       string   `json:"path"`
	Source     string   `json:"source"`
	Error      string   `json:"error,omitempty"`
	Files      int      `json:"files"`
	Bytes      int64    `json:"bytes"`
	Ignored    int      `json:"ignored"`
	Skipped    int      `json:"skipped"`
	Suspicious []string `json:"suspicious"`
	TooBig     []string `json:"too_big"`
}

// PythonRequest — AI kodi (python_run); Conf — admin qöllagan db-read.conf (proksi faqat şu bazalarga); Mode — pyrun
// rejimi (ruxsatni backend tekşirgan; agent vaqt, xotira va sörov limitlarini şundan oladi).
type PythonRequest struct {
	Server Server `json:"server"`
	Folder string `json:"folder"`
	Conf   string `json:"conf"`
	Code   string `json:"code"`
	Mode   string `json:"mode"`
}

// PythonStarted — agent işni fonda boşladi.
type PythonStarted struct {
	ID string `json:"id"`
}

// PythonJobRequest — bitta iş (töxtatiş).
type PythonJobRequest struct {
	ID string `json:"id"`
}

// PythonStatusRequest — bir neça iş holati (backend kuzatuvçisi).
type PythonStatusRequest struct {
	IDs []string `json:"ids"`
}

// PythonStatus — Running — hali yuryapti; aks holda Result (agent bilmagan id — PythonLost).
type PythonStatus struct {
	ID      string       `json:"id"`
	Running bool         `json:"running"`
	Result  PythonResult `json:"result"`
}

// PythonStatuses — sörovdagi har id uçun.
type PythonStatuses struct {
	Jobs []PythonStatus `json:"jobs"`
}

// Log oqimlari.
const (
	PythonStdout = "stdout"
	PythonStderr = "stderr"
)

// PythonLogRequest — töliq log bölagi Offset dan.
type PythonLogRequest struct {
	ID     string `json:"id"`
	Stream string `json:"stream"`
	Offset int64  `json:"offset"`
}

// PythonLog — bölak (Next — keyingi offset; Size — fayl hajmi; Truncated — log çegarasiga yetdi, ortiği yozilmagan).
type PythonLog struct {
	Data      string `json:"data"`
	Next      int64  `json:"next"`
	Size      int64  `json:"size"`
	Running   bool   `json:"running"`
	Truncated bool   `json:"truncated"`
}

// Python işi natijasi (Status).
const (
	PythonOK      = "ok"
	PythonError   = "error"
	PythonTimeout = "timeout"
	PythonOOM     = "oom"
	// PythonKilled — admin, AI yoki ruxsat tugagani uçun töxtatildi.
	PythonKilled = "killed"
	// PythonLost — agent qayta işga tuşdi (konteyner töxtatildi) yoki iş agentda yöq.
	PythonLost = "lost"
)

// PythonResult — çiqiş (qirqilgan) va sarf.
type PythonResult struct {
	Status     string `json:"status"`
	ExitCode   int    `json:"exit_code"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	Truncated  bool   `json:"truncated,omitempty"`
	Queries    int    `json:"queries"`
	Rows       int    `json:"rows"`
	DurationMS int64  `json:"duration_ms"`
}

// GitChangesRequest — hamma repolarning commit qilinmagan özgarişlari va oxirgi commitlari.
type GitChangesRequest struct {
	Folder string `json:"folder"`
}

// GitCommitRequest — bitta commit fayllari (birinçi ota-commitga nisbatan).
type GitCommitRequest struct {
	Folder string `json:"folder"`
	Repo   string `json:"repo"`
	Commit string `json:"commit"`
}

// GitFileRequest — bitta fayl: Commit böş — HEAD va işçi nusxa. Path va OldPath — röyxatdagi juftlik.
type GitFileRequest struct {
	Folder  string `json:"folder"`
	Repo    string `json:"repo"`
	Commit  string `json:"commit"`
	Path    string `json:"path"`
	OldPath string `json:"old_path"`
}

// GitSaveRequest — tanlangan fayllarni (GitFile.Path) commit qiliş. Head — panel körgan HEAD (böş — hali commit yöq).
type GitSaveRequest struct {
	Folder  string   `json:"folder"`
	Repo    string   `json:"repo"`
	Head    string   `json:"head"`
	Message string   `json:"message"`
	Paths   []string `json:"paths"`
}

// GitSaved — yangi HEAD.
type GitSaved struct {
	Head string `json:"head"`
}

// GitPushRequest — hozirgi branch ni origin ga push qiliş (Head — panel körgan HEAD).
type GitPushRequest struct {
	Folder string `json:"folder"`
	Repo   string `json:"repo"`
	Head   string `json:"head"`
}

// Fayl holati (GitFile.Status).
const (
	GitAdded    = "A"
	GitModified = "M"
	GitDeleted  = "D"
	GitRenamed  = "R"
)

// GitFile — özgargan fayl. Path — repo ildiziga nisbatan; Hidden — sir (mazmuni berilmaydi).
type GitFile struct {
	Path    string `json:"path"`
	OldPath string `json:"old_path,omitempty"`
	Status  string `json:"status"`
	Add     int    `json:"add"`
	Del     int    `json:"del"`
	Binary  bool   `json:"binary,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"`
}

type GitCommit struct {
	SHA     string `json:"sha"`
	Author  string `json:"author"`
	Time    int64  `json:"time"`
	Subject string `json:"subject"`
}

// GitRepo — Name "." bölsa papkaning özi repo. Error — git öqilmadi (qolgan repolar körsatiladi).
type GitRepo struct {
	Name      string      `json:"name"`
	Branch    string      `json:"branch"`
	Head      string      `json:"head"`
	Files     []GitFile   `json:"files"`
	Commits   []GitCommit `json:"commits"`
	Truncated bool        `json:"truncated,omitempty"`
	// Unpushed — origin da yöq commitlar soni; CanPush — paneldan push işlaydi (branch da, origin — GitHub SSH).
	Unpushed int    `json:"unpushed"`
	CanPush  bool   `json:"can_push"`
	Error    string `json:"error,omitempty"`
}

type GitChanges struct {
	Repos []GitRepo `json:"repos"`
}

type GitCommitFiles struct {
	Files     []GitFile `json:"files"`
	Truncated bool      `json:"truncated,omitempty"`
}

// GitFileContent — ikki tomon matni (Binary, Hidden, TooLarge bölsa — böş).
type GitFileContent struct {
	GitFile
	Old      string `json:"old"`
	New      string `json:"new"`
	TooLarge bool   `json:"too_large,omitempty"`
}
