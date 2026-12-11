package web

// MCP: db-read.conf va log-read.conf ni AI tayyorlaşi uçun — qóllanma va tekşiruv (faqat matn tahlili; serverga ulanmaydi).

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shranet/lens-backend/internal/readconf"
)

type guideOut struct {
	Guide string `json:"guide"`
}

func (t tools) readConfGuide(_ context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, guideOut, error) {
	if _, err := userOf(req); err != nil {
		return nil, guideOut{}, err
	}
	return nil, guideOut{Guide: readconf.Guide}, nil
}

type readConfCheckIn struct {
	Project string  `json:"project" jsonschema:"proyekt papkasi nomi (projects dan)"`
	DBRead  *string `json:"db_read,omitempty" jsonschema:"db-read.conf ning yangi matni; berilmasa — git dagi (commit qilingan) matn"`
	LogRead *string `json:"log_read,omitempty" jsonschema:"log-read.conf ning yangi matni; berilmasa — git dagi (commit qilingan) matn"`
}

// confCheck — bitta fayl: Source — matn qayerdan (text | git | none); Git/Applied — tekşirilgan matn git dagi va admin
// qóllagan holat bilan bir xilmi (same | differs | absent / not_applied).
type confCheck struct {
	Path    string `json:"path"`
	Source  string `json:"source"`
	Git     string `json:"git"`
	Applied string `json:"applied"`
	readconf.Report
}

type readConfCheckOut struct {
	DBRead  confCheck `json:"db_read"`
	LogRead confCheck `json:"log_read"`
	Next    string    `json:"next"`
}

func (t tools) readConfCheck(ctx context.Context, req *mcp.CallToolRequest, in readConfCheckIn) (*mcp.CallToolResult, readConfCheckOut, error) {
	u, err := userOf(req)
	if err != nil {
		return nil, readConfCheckOut{}, err
	}
	p, err := t.core.Project(ctx, u, in.Project)
	if err != nil {
		return nil, readConfCheckOut{}, toolErr(err)
	}
	info, err := t.core.Agent.Info(ctx, in.Project)
	if err != nil {
		return nil, readConfCheckOut{}, toolErr(err)
	}
	pick := func(given *string, present bool, gitText, gitSHA string) (c confCheck, text string, ok bool) {
		c.Git = "absent"
		if present {
			c.Git = "same"
		}
		switch {
		case given != nil:
			c.Source, text = "text", *given
			if present && readconf.SHA(text) != gitSHA {
				c.Git = "differs"
			}
		case present:
			c.Source, text = "git", gitText
		default:
			c.Source, c.Applied = "none", "not_applied"
			c.Report = readconf.Report{Error: "fayl yóq: docs repoda commit qilinmagan — matnni db_read/log_read bilan bering", Warnings: []string{}}
			return c, "", false
		}
		return c, text, true
	}
	// applied — admin qóllagan sha bilan solişturiş.
	applied := func(c *confCheck, text, sha string, err error) error {
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			c.Applied = "not_applied"
		case err != nil:
			return err
		case readconf.SHA(text) == sha:
			c.Applied = "same"
		default:
			c.Applied = "differs"
		}
		return nil
	}
	var out readConfCheckOut
	dbPath, logPath := readconf.DBPath, readconf.LogPath
	if info.DocsRepo != "" && info.DocsRepo != "." {
		dbPath, logPath = info.DocsRepo+"/"+dbPath, info.DocsRepo+"/"+logPath
	}
	c, text, ok := pick(in.DBRead, info.DBConf.Present, info.DBConf.Text, info.DBConf.SHA)
	if ok {
		c.Report = readconf.CheckDB(text)
		da, err := t.core.Q.GetDBApplied(ctx, p.ID)
		if err := applied(&c, text, da.ConfSha, err); err != nil {
			return nil, readConfCheckOut{}, toolErr(err)
		}
	}
	c.Path = dbPath
	out.DBRead = c
	c, text, ok = pick(in.LogRead, info.LogConf.Present, info.LogConf.Text, info.LogConf.SHA)
	if ok {
		c.Report = readconf.CheckLog(text, info.DeployName)
		la, err := t.core.Q.GetLogApplied(ctx, p.ID)
		if err := applied(&c, text, la.ConfSha, err); err != nil {
			return nil, readConfCheckOut{}, toolErr(err)
		}
	}
	c.Path = logPath
	out.LogRead = c
	out.Next = "Xato bólsa tuzatib qayta tekşiring; warnings ni kórib çiqing. git: differs/absent — faylni docs repoda commit va " +
		"push qiling. applied: differs/not_applied — foydalanuvçiga ayting: admin panelda proyekt → Ma'lumot → «Qóllaş» bosişi " +
		"kerak, şundan keyin kuçga kiradi. Qóllanma — read_conf_guide."
	if info.DocsRepo == "" {
		out.Next = "Proyektda docs repo (*-docs, *docs yoki papkaning ózi) topilmadi — fayllar docs reponing deploy/ papkasida yoki ildizida bólişi kerak. " + out.Next
	}
	return nil, out, nil
}
