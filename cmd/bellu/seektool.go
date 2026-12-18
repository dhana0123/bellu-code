package main

import (
	"context"
	"encoding/json"
	"log"
	"log/slog"
	"os"
	"sync"

	"github.com/dhana0123/bellu-code/internal/config"
	"github.com/dhana0123/bellu-code/internal/core/tool"
	"github.com/dhana0123/bellu-code/internal/seek"
	"github.com/dhana0123/bellu-code/internal/seek/bskg"
)

var (
	seekOnce sync.Once
	seekRet  *seek.Retriever
)

// seekRetriever returns the CVE retriever over the Bellu security knowledge
// graph, built once; nil when seek or the graph client is not configured.
// The graph's MCP server and the agent's seek tool share it.
func seekRetriever(logger *log.Logger) *seek.Retriever {
	seekOnce.Do(func() {
		sc, err := config.LoadSeek(os.LookupEnv)
		if err != nil {
			logger.Println("warning: seek config:", err)
			return
		}
		for _, w := range sc.Warnings {
			logger.Println("warning: seek:", w)
		}
		bc, ok, err := bskg.Load(os.LookupEnv)
		if err != nil {
			logger.Println("warning: seek config:", err)
		}
		if !ok || len(sc.Warnings) > 0 {
			return
		}
		client, err := bskg.New(bc)
		if err != nil {
			logger.Println("warning: seek client:", err)
			return
		}
		seekRet = seek.NewRetriever(client, seek.Config{MinRelevance: sc.MinRelevance}, slog.Default())
	})
	return seekRet
}

// seekTool adapts the retriever to the agent's seek tool.
type seekTool struct{ r *seek.Retriever }

func (s seekTool) Retrieve(ctx context.Context, args json.RawMessage) (string, bool) {
	return s.r.Call(ctx, args)
}

// agentSeek is the seek tool's retriever, or nil (not a typed nil) when the
// knowledge graph is not configured, so the tool and the seek subagent stay
// off.
func agentSeek(logger *log.Logger) tool.SeekRetriever {
	if r := seekRetriever(logger); r != nil {
		return seekTool{r}
	}
	return nil
}
