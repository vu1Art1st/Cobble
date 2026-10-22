package mcp

import (
	"context"
	"os/exec"
	"testing"
	"time"
)

func TestClientListAndCall(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}
	script := `
import json, sys
for line in sys.stdin:
    req=json.loads(line)
    method=req.get("method")
    if method=="initialize":
        print(json.dumps({"jsonrpc":"2.0","id":req["id"],"result":{}}), flush=True)
    elif method=="tools/list":
        print(json.dumps({"jsonrpc":"2.0","id":req["id"],"result":{"tools":[{"name":"echo","description":"echo"}]}}), flush=True)
    elif method=="tools/call":
        print(json.dumps({"jsonrpc":"2.0","id":req["id"],"result":{"content":req.get("params",{}).get("arguments",{})}}), flush=True)
`
	ctx := context.Background()
	c, err := Start(ctx, []string{"python3", "-c", script}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	tools, err := c.ListTools(ctx)
	if err != nil || len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("tools=%+v err=%v", tools, err)
	}
	if _, err := c.CallTool(ctx, "echo", map[string]any{"x": 1}); err != nil {
		t.Fatal(err)
	}
}
