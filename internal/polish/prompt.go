package polish

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/hhx465453939/stemscribe/internal/provider"
)

// The default prompt is the owner-provided editorial template. It is embedded
// verbatim (the text contains Markdown backticks, so a Go raw string would not
// work) and is never paraphrased in code.
//
//go:embed default_prompt.md
var embeddedDefault string

// DefaultPromptText is what the UI shows before the user customises anything.
var DefaultPromptText = strings.TrimSpace(embeddedDefault)

// anchorContract is appended after the user's prompt and wins over any
// conflicting OutputFormat instruction: without it, a "write a report" prompt
// would drop every [HH:MM:SS] anchor and the whole episode would degrade.
const anchorContract = `## 输出硬约束（优先级高于以上任何格式要求）
1. <transcript> 内的每一行都以 [HH:MM:SS] 开头；输出中每一行转录正文也必须以对应的 [HH:MM:SS] 开头。
2. 不得新增、合并、删除或改写锚点；锚点必须来自输入。
3. 可以在第一个锚点之前放标题/摘要，在最后一个锚点之后放关键要点/待确认列表；这些区块不得包含时间戳，也不得替代锚点正文。
4. 无法确定的内容保留原文并标 [?]，不要猜测。
5. 输出语言与输入语言一致（除非输入明确要求翻译）。
6. 只输出编辑后的内容，不要解释你的处理过程。`

const plainContract = `## 输出硬约束（优先级高于以上任何格式要求）
1. 不新增、不臆测原文没有的事实、观点或结论；不改变原意。
2. 无法确定的内容保留原文并标 [?]。
3. 输出语言与输入语言一致（除非输入明确要求翻译）。
4. 只输出编辑后的内容，不要解释你的处理过程。`

// PromptIDFor names the prompt in artifact metadata: "custom" whenever the user
// supplied text, otherwise the built-in id.
func PromptIDFor(custom string) string {
	if strings.TrimSpace(custom) == "" {
		return PromptID
	}
	return "custom"
}

// promptBody resolves the effective template.
func promptBody(custom string) string {
	if t := strings.TrimSpace(custom); t != "" {
		return t
	}
	return DefaultPromptText
}

func anchoredSystem(custom string) string {
	return promptBody(custom) + "\n\n" + anchorContract
}

func plainSystem(custom string) string {
	return promptBody(custom) + "\n\n" + plainContract
}

// PromptHash covers the effective body and both contracts, so editing either the
// user's text or the anchor rules invalidates the polish stage.
func PromptHash(custom string) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s|%s",
		PromptIDFor(custom), PromptVersion, promptBody(custom), anchorContract, plainContract)))
	return hex.EncodeToString(h[:])[:12]
}

// withPromptBudget subtracts the system prompt from the per-request budget.
//
// The editorial template is a few thousand tokens; ignoring it made every chunk
// of a small-context endpoint exceed the window. 512 is the floor so a chunk still
// carries a useful amount of text.
func withPromptBudget(caps provider.Caps, system string) int {
	budget := BlockBudget(caps) - provider.EstimateTokens(system)
	if budget < 512 {
		budget = 512
	}
	return budget
}
