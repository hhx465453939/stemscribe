package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/hhx465453939/stemscribe/internal/config"
	"github.com/hhx465453939/stemscribe/internal/llmctl"
	"github.com/hhx465453939/stemscribe/internal/llmstore"
	"github.com/hhx465453939/stemscribe/internal/provider"
)

// cmdLLM lets the owner verify a gateway without opening the UI.
//
// It is the same store and the same jobs the window uses, so a passing CLI check
// is evidence about the real path, not about a second implementation.
func cmdLLM(args []string) int {
	if len(args) == 0 {
		llmUsage()
		return 2
	}
	switch args[0] {
	case "add":
		return llmAdd(args[1:])
	case "list":
		return llmList(args[1:])
	case "remove":
		return llmRemove(args[1:])
	case "test":
		return llmTest(args[1:])
	case "models":
		return llmModels(args[1:])
	case "polish":
		return llmPolish(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "unknown llm command %q\n\n", args[0])
		llmUsage()
		return 2
	}
}

func llmUsage() {
	fmt.Fprint(os.Stderr, `usage:
  stemscribe llm add    -id <id> -url <base-url> [-key <key>] [-label <label>] [-kind openai_compat|anthropic] [-timeout 300] [-disabled]
  stemscribe llm list   [-workdir <dir>]
  stemscribe llm remove -id <id>
  stemscribe llm test   -id <id>
  stemscribe llm models -id <id> [-refresh] [-select id1,id2]
  stemscribe llm polish (-file <path> | -text <text>) -provider <id> -model <id> [-out <dir>] [-prompt <id>]
`)
}

func llmWorkdir(flagValue string) (string, int) {
	if strings.TrimSpace(flagValue) != "" {
		return flagValue, 0
	}
	wd, err := config.DefaultWorkdir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "workdir: %v\n", err)
		return "", 1
	}
	return wd, 0
}

func llmAdd(args []string) int {
	fs := flag.NewFlagSet("llm add", flag.ContinueOnError)
	id := fs.String("id", "", "provider id")
	url := fs.String("url", "", "base URL, e.g. http://127.0.0.1:8080/v1")
	key := fs.String("key", "", "API key (empty for local endpoints)")
	label := fs.String("label", "", "display label")
	kind := fs.String("kind", string(provider.KindOpenAICompat), "openai_compat or anthropic")
	timeout := fs.Int("timeout", 300, "request timeout in seconds")
	disabled := fs.Bool("disabled", false, "store without enabling it")
	wdFlag := fs.String("workdir", "", "work directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *id == "" || *url == "" {
		fmt.Fprintln(os.Stderr, "llm add: -id and -url are required")
		return 2
	}
	wd, code := llmWorkdir(*wdFlag)
	if code != 0 {
		return code
	}
	st, err := llmstore.Open(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open provider store: %v\n", err)
		return 1
	}
	var keyPtr *string
	if *key != "" {
		keyPtr = key
	}
	v, err := st.Upsert(llmstore.Provider{
		ID:       *id,
		Label:    *label,
		Kind:     provider.Kind(*kind),
		BaseURL:  *url,
		TimeoutS: *timeout,
		Enabled:  !*disabled,
	}, keyPtr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "save provider: %v\n", err)
		return 1
	}
	fmt.Printf("%s · %s · %s · key=%v · persisted=%v\n",
		v.ID, v.Label, v.BaseURL, v.HasSecret, v.SecretsPersisted)
	if v.HasSecret && !v.SecretsPersisted {
		fmt.Println("warning: no OS secret store on this platform; the key works for this process only")
	}
	return 0
}

func llmList(args []string) int {
	fs := flag.NewFlagSet("llm list", flag.ContinueOnError)
	wdFlag := fs.String("workdir", "", "work directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	wd, code := llmWorkdir(*wdFlag)
	if code != 0 {
		return code
	}
	st, err := llmstore.Open(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open provider store: %v\n", err)
		return 1
	}
	providers := st.List()
	if len(providers) == 0 {
		fmt.Println("no providers configured")
		return 0
	}
	for _, p := range providers {
		selected := 0
		for _, m := range p.Models {
			if m.Selected {
				selected++
			}
		}
		fmt.Printf("%-20s %-16s %-40s enabled=%-5v key=%-5v models=%d selected=%d\n",
			p.ID, p.Label, p.BaseURL, p.Enabled, p.HasSecret, len(p.Models), selected)
	}
	return 0
}

func llmRemove(args []string) int {
	fs := flag.NewFlagSet("llm remove", flag.ContinueOnError)
	id := fs.String("id", "", "provider id")
	wdFlag := fs.String("workdir", "", "work directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *id == "" {
		fmt.Fprintln(os.Stderr, "llm remove: -id is required")
		return 2
	}
	wd, code := llmWorkdir(*wdFlag)
	if code != 0 {
		return code
	}
	st, err := llmstore.Open(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open provider store: %v\n", err)
		return 1
	}
	if err = st.Delete(*id); err != nil {
		fmt.Fprintf(os.Stderr, "remove provider: %v\n", err)
		return 1
	}
	fmt.Printf("removed %s\n", *id)
	return 0
}

func llmTest(args []string) int {
	fs := flag.NewFlagSet("llm test", flag.ContinueOnError)
	id := fs.String("id", "", "provider id")
	wdFlag := fs.String("workdir", "", "work directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *id == "" {
		fmt.Fprintln(os.Stderr, "llm test: -id is required")
		return 2
	}
	wd, code := llmWorkdir(*wdFlag)
	if code != 0 {
		return code
	}
	st, err := llmstore.Open(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open provider store: %v\n", err)
		return 1
	}
	res := llmstore.NewService(st).Test(context.Background(), *id)
	if res.OK {
		fmt.Printf("OK · %d ms · %d models · %s\n", res.LatencyMS, res.ModelCount, res.Message)
		return 0
	}
	fmt.Printf("FAIL · %s · %s", res.ErrorKind, res.Message)
	if res.Status > 0 {
		fmt.Printf(" (HTTP %d)", res.Status)
	}
	fmt.Println()
	return 1
}

func llmModels(args []string) int {
	fs := flag.NewFlagSet("llm models", flag.ContinueOnError)
	id := fs.String("id", "", "provider id")
	refresh := fs.Bool("refresh", false, "re-fetch the model list from the endpoint")
	selectCSV := fs.String("select", "", "comma-separated model ids to mark as selected (empty leaves selection alone)")
	wdFlag := fs.String("workdir", "", "work directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *id == "" {
		fmt.Fprintln(os.Stderr, "llm models: -id is required")
		return 2
	}
	wd, code := llmWorkdir(*wdFlag)
	if code != 0 {
		return code
	}
	st, err := llmstore.Open(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open provider store: %v\n", err)
		return 1
	}
	svc := llmstore.NewService(st)
	if *refresh {
		v, refreshErr := svc.Refresh(context.Background(), *id)
		if refreshErr != nil {
			fmt.Fprintf(os.Stderr, "refresh: %v\n", refreshErr)
			return 1
		}
		fmt.Printf("refreshed %s: %d models\n", v.ID, len(v.Models))
	}
	if *selectCSV != "" {
		var ids []string
		for _, s := range strings.Split(*selectCSV, ",") {
			if s = strings.TrimSpace(s); s != "" {
				ids = append(ids, s)
			}
		}
		v, selErr := st.SetSelected(*id, ids)
		if selErr != nil {
			fmt.Fprintf(os.Stderr, "select: %v\n", selErr)
			return 1
		}
		fmt.Printf("selected %d model(s)\n", len(ids))
		_ = v
	}
	v, ok := st.Get(*id)
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown provider %q\n", *id)
		return 1
	}
	if len(v.Models) == 0 {
		fmt.Println("no models; run with -refresh first")
		return 0
	}
	for _, m := range v.Models {
		mark := " "
		if m.Selected {
			mark = "x"
		}
		stale := ""
		if m.Stale {
			stale = " [stale]"
		}
		fmt.Printf("[%s] %-48s ctx=%-8d out=%-6d %s%s\n",
			mark, m.ID, m.Caps.ContextWindow, m.Caps.MaxOutputTokens, m.CapsSource, stale)
	}
	return 0
}

func llmPolish(args []string) int {
	fs := flag.NewFlagSet("llm polish", flag.ContinueOnError)
	file := fs.String("file", "", "input .txt/.md/.srt/.vtt/.json")
	text := fs.String("text", "", "input text (instead of -file)")
	providerID := fs.String("provider", "", "provider id")
	modelID := fs.String("model", "", "model id")
	outDir := fs.String("out", "", "output folder (default: <workdir>/libraries/polish)")
	promptID := fs.String("prompt", "", "prompt id (default: clean-transcript)")
	wdFlag := fs.String("workdir", "", "work directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *providerID == "" || *modelID == "" {
		fmt.Fprintln(os.Stderr, "llm polish: -provider and -model are required")
		return 2
	}
	wd, code := llmWorkdir(*wdFlag)
	if code != 0 {
		return code
	}
	st, err := llmstore.Open(wd)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open provider store: %v\n", err)
		return 1
	}
	svc := llmstore.NewService(st)
	jobs := llmctl.New(wd, svc)
	id, err := jobs.Start(llmctl.Request{
		InputPath:  *file,
		Text:       *text,
		ProviderID: *providerID,
		ModelID:    *modelID,
		PromptID:   *promptID,
		OutputDir:  *outDir,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "start polish: %v\n", err)
		return 1
	}
	fmt.Printf("job %s started\n", id)
	for {
		time.Sleep(200 * time.Millisecond)
		stt, ok := jobs.Get(id)
		if !ok {
			fmt.Fprintln(os.Stderr, "job disappeared")
			return 1
		}
		switch stt.State {
		case llmctl.StateDone:
			fmt.Printf("done · %d blocks · %d degraded · %d ms\n", stt.Blocks, stt.Degraded, stt.ElapsedMS)
			fmt.Printf("output: %s\n", stt.OutputPath)
			fmt.Printf("meta:   %s\n", stt.MetaPath)
			return 0
		case llmctl.StateFailed:
			fmt.Fprintf(os.Stderr, "failed: %s\n", stt.Message)
			return 1
		case llmctl.StateCanceled:
			fmt.Fprintln(os.Stderr, "canceled")
			return 1
		}
		if stt.Percent > 0 {
			fmt.Printf("\r%d%% (%d blocks)", stt.Percent, stt.Blocks)
		}
	}
}
