// Package agentapi — backend va agent orasidagi sórov/javob turlari va mijoz (unix socket ustida HTTP/JSON).
//
// Agent — serverga SSH kaliti, docker socket va proyektlar papkasi bor yagona jarayon. Backend unga faqat şu
// paketdagi qat'iy sórovlarni yuboradi; agent har birini ózi yana tekşiradi.
package agentapi

import "time"

// Xato kodlari (MCP va panel javobi, audit).
const (
	CodeNotConfigured     = "not_configured"
	CodeConfigInvalid     = "config_invalid"
	CodeServerUnknown     = "server_unknown"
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
)

// Failure — agentning tuşunarli xatosi (Message — userga/AI ga kórsatiladi, sir va IP siz).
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

// Target — deploy/targets/<nom>.json (yoki eski formatdagi conf ning server qatori).
type Target struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Server string `json:"server"` // IPv4:port
	Error  string `json:"error,omitempty"`
}

// Conf — docs repodagi fayl (commit qilingan holati).
type Conf struct {
	Present bool   `json:"present"`
	Path    string `json:"path,omitempty"`
	Text    string `json:"text,omitempty"`
	SHA     string `json:"sha,omitempty"`
	Error   string `json:"error,omitempty"`
}

// ProjectInfo — proyekt papkasidan óqilgan hamma narsa.
type ProjectInfo struct {
	Folder   string   `json:"folder"`
	DocsRepo string   `json:"docs_repo"`
	Repos    []string `json:"repos"`
	Targets  []Target `json:"targets"`
	DBConf   Conf     `json:"db_conf"`
	DBs      []string `json:"dbs"`
	LogConf  Conf     `json:"log_conf"`
	// LogProject — log-read.conf dagi project (serverda /opt/<nom>).
	LogProject string `json:"log_project"`
	Devbox     Conf   `json:"devbox"`
}

// DB sórov turlari.
const (
	DBKindList   = "list"
	DBKindSchema = "schema"
	DBKindQuery  = "query"
)

// DBRequest — prod bazaga bitta sórov.
type DBRequest struct {
	Folder string `json:"folder"`
	Target string `json:"target"`
	Kind   string `json:"kind"`
	DB     string `json:"db,omitempty"`
	SQL    string `json:"sql,omitempty"`
}

// DBResult — natija (qatorlar matn kórinişida, NULL — "NULL").
type DBResult struct {
	Columns   []string   `json:"columns"`
	Rows      [][]string `json:"rows"`
	Truncated bool       `json:"truncated"`
	Databases []string   `json:"databases,omitempty"`
	Millis    int64      `json:"ms"`
}

// ApplyRequest — target serveriga deploy_readonly rol va ruxsatlarini órnatiş. Others — boşqa qóşilgan proyektlar:
// şu serverga yozilganlarining qoidalari ham birlaştiriladi (rol server başiga bitta).
type ApplyRequest struct {
	Folder string   `json:"folder"`
	Target string   `json:"target"`
	Others []string `json:"others"`
}

// ApplyResult — skript chiqişi (operator uçun).
type ApplyResult struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
	// SHA — qóllangan db-read.conf ning sha256 i (Folder niki).
	SHA string `json:"sha"`
}

// Log manbalari.
var LogSources = []string{"overview", "app", "nginx-access", "nginx-error", "postgres", "pg-stats", "redis"}

// LogsRequest — prod loglar.
type LogsRequest struct {
	Folder string `json:"folder"`
	// Project — admin qóllagan log-read.conf dagi project (backend log_applied dan qóyadi; git dagi emas).
	Project string   `json:"project"`
	Target  string   `json:"target"`
	Sources []string `json:"sources"`
	App     string   `json:"app,omitempty"`
	Since   string   `json:"since,omitempty"`
	Lines   int      `json:"lines,omitempty"`
	Grep    string   `json:"grep,omitempty"`
	FullPII bool     `json:"full_pii,omitempty"`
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

// DevRequest — bitta (user, proyekt) konteyneri. SSHKeys — faqat start da.
type DevRequest struct {
	User    string   `json:"user"`
	Folder  string   `json:"folder"`
	SSHKeys []string `json:"ssh_keys,omitempty"`
}

// DevStatus — konteyner holati.
type DevStatus struct {
	User            string     `json:"user"`
	Folder          string     `json:"folder"`
	State           string     `json:"state"`
	IDEURL          string     `json:"ide_url,omitempty"`
	IDEWorkspaceURL string     `json:"ide_workspace_url,omitempty"`
	SSHHost         string     `json:"ssh_host,omitempty"`
	SSHPort         int        `json:"ssh_port,omitempty"`
	SSHConfig       string     `json:"ssh_config,omitempty"`
	StartedAt       *time.Time `json:"started_at,omitempty"`
	LastActiveAt    *time.Time `json:"last_active_at,omitempty"`
	Image           string     `json:"image,omitempty"`
	Error           string     `json:"error,omitempty"`
	LogTail         string     `json:"log_tail,omitempty"`
}

// DevList — hamma konteynerlar (admin).
type DevList struct {
	Items []DevStatus `json:"items"`
}

// Health — agentning óz tekşiruvlari (admin «Tizim holati» sahifasi).
type Health struct {
	Checks []Check `json:"checks"`
}

// Check — bitta tekşiruv: nima, natija va tuşuntiriş (owner uçun, nima qiliş kerakligi bilan).
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}
