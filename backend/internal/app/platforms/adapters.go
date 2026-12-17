// Package platforms assembles the adapters registered by the panel.
package platforms

import (
	"codearts2api/internal/antigravity"
	"codearts2api/internal/awsquick"
	"codearts2api/internal/bedrock"
	"codearts2api/internal/chatgpt"
	"codearts2api/internal/claude"
	"codearts2api/internal/cline"
	"codearts2api/internal/commandcode"
	"codearts2api/internal/custom"
	"codearts2api/internal/deepseek"
	"codearts2api/internal/gemini"
	"codearts2api/internal/grok"
	"codearts2api/internal/kimi"
	"codearts2api/internal/kiro"
	"codearts2api/internal/minimax"
	"codearts2api/internal/mobileclaw"
	"codearts2api/internal/officeace"
	"codearts2api/internal/opencode"
	"codearts2api/internal/provider"
	"codearts2api/internal/qoder"
	"codearts2api/internal/raccoon"
	"codearts2api/internal/teleagent"
	"codearts2api/internal/trae"
	"codearts2api/internal/typesafe"
	"codearts2api/internal/vertex"
	"codearts2api/internal/workbuddy"
	"codearts2api/internal/zhipu"
)

func New() []provider.Adapter {
	return []provider.Adapter{
		custom.New(),
		workbuddy.New(),
		trae.New(),
		qoder.New(),
		kiro.New(),
		chatgpt.New(),
		claude.New(),
		teleagent.New(),
		mobileclaw.New(),
		officeace.New(),
		raccoon.New(),
		deepseek.New(),
		zhipu.New(),
		kimi.New(),
		minimax.New(),
		gemini.New(),
		antigravity.New(),
		grok.New(),
		opencode.New(),
		commandcode.New(),
		cline.New(),
		typesafe.New(),
		awsquick.New(),
		bedrock.New(),
		vertex.New(),
	}
}
