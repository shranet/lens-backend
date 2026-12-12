package web

// MCP: devbox.json ni AI tayyorlaşi uçun — qóllanma va tekşiruv (devspec — «Işga tuşiriş» bilan bir xil qoidalar).

import (
	"context"
	"errors"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/shranet/lens-backend/internal/devspec"
	"github.com/shranet/lens-backend/internal/readconf"
)

func (t tools) devboxGuide(_ context.Context, req *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, guideOut, error) {
	if _, err := userOf(req); err != nil {
		return nil, guideOut{}, err
	}
	return nil, guideOut{Guide: devspec.Guide + "\n## Base image relizlari va paket nomlari\n\n" + devspec.FactsText()}, nil
}

type devboxCheckIn struct {
	Project string  `json:"project" jsonschema:"proyekt papkasi nomi (projects dan)"`
	Devbox  *string `json:"devbox,omitempty" jsonschema:"devbox.json ning yangi matni; berilmasa — git dagi (commit qilingan) fayl"`
}

type devboxIssue struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Package string `json:"package,omitempty"`
	Suggest string `json:"suggest,omitempty"`
}

type devboxCheckOut struct {
	Path     string          `json:"path"`
	Source   string          `json:"source"`
	Git      string          `json:"git"`
	OK       bool            `json:"ok"`
	Error    string          `json:"error,omitempty"`
	Issues   []devboxIssue   `json:"issues"`
	Warnings []string        `json:"warnings"`
	Config   *devspec.Config `json:"config,omitempty"`
	Image    string          `json:"image,omitempty"`
	Next     string          `json:"next"`
}

func (t tools) devboxCheck(ctx context.Context, req *mcp.CallToolRequest, in devboxCheckIn) (*mcp.CallToolResult, devboxCheckOut, error) {
	u, err := userOf(req)
	if err != nil {
		return nil, devboxCheckOut{}, err
	}
	if _, err := t.core.Project(ctx, u, in.Project); err != nil {
		return nil, devboxCheckOut{}, toolErr(err)
	}
	info, err := t.core.Agent.Info(ctx, in.Project)
	if err != nil {
		return nil, devboxCheckOut{}, toolErr(err)
	}
	out := devboxCheckOut{Issues: []devboxIssue{}, Warnings: []string{}, Git: "absent",
		Next: "Xato bólsa tuzatib qayta tekşiring. git: differs/absent — faylni commit va push qiling; keyin foydalanuvçiga: " +
			"panel → proyekt → «Dev konteyner» → «Işga tuşiriş». Qóllanma — devbox_guide."}
	switch {
	case info.Devbox.Present:
		out.Path = info.Devbox.Path
	case info.DocsRepo == ".":
		out.Path = "devbox.json"
	case info.DocsRepo != "":
		out.Path = info.DocsRepo + "/devbox.json"
	default:
		out.Next = "Proyektda docs repo (*-docs, *docs yoki papkaning ózi) topilmadi — devbox.json docs repo ildizida bólişi kerak. " + out.Next
	}
	var text string
	switch {
	case in.Devbox != nil:
		out.Source, text = "text", *in.Devbox
		if info.Devbox.Present {
			out.Git = "same"
			if readconf.SHA(text) != info.Devbox.SHA {
				out.Git = "differs"
			}
		}
	case info.Devbox.Present:
		out.Source, out.Git, text = "git", "same", info.Devbox.Text
	default:
		out.Source, out.Error = "none", "devbox.json yóq: docs repoda commit qilinmagan — matnni devbox bilan bering"
		return nil, out, nil
	}
	c, err := devspec.Decode([]byte(text))
	if err != nil {
		out.Error = "JSON yaroqsiz (nomaʼlum maydon, notóǵri tur yoki 64 KiB dan katta): " + err.Error()
		return nil, out, nil
	}
	var fe devspec.Errors
	if err := devspec.Validate(c); errors.As(err, &fe) {
		fields := make([]string, 0, len(fe))
		for f := range fe {
			fields = append(fields, f)
		}
		slices.Sort(fields)
		for _, f := range fields {
			is := fe[f]
			d := devboxIssue{Field: f, Code: is.Code, Message: devspec.CodeText[is.Code]}
			d.Package, _ = is.Params["package"].(string)
			d.Suggest, _ = is.Params["suggest"].(string)
			out.Issues = append(out.Issues, d)
		}
		out.Error = "maydon xatolari — issues"
		return nil, out, nil
	} else if err != nil {
		out.Error = err.Error()
		return nil, out, nil
	}
	out.OK, out.Config = true, &c
	if len(c.Pip) == 0 {
		out.Image = "slens-dev/devbox:" + devspec.Hash(c)
	} else {
		out.Warnings = append(out.Warnings, "pip fayllari (mavjudligi, faqat PyPI paketlari) dev konteyner işga tuşganda tekşiriladi; "+
			"image tegi requirements matniga ham boǵliq")
	}
	if c.Compose != "" {
		out.Warnings = append(out.Warnings, "compose slens da işlatilmaydi (dev konteyner compose stekiga ulanmaydi) — \"\" qoldiring")
	}
	if !c.IDE {
		out.Warnings = append(out.Warnings, "ide: false e'tiborsiz — slens da brauzer IDE doim yoqiladi (SSH yóq)")
	}
	return nil, out, nil
}
