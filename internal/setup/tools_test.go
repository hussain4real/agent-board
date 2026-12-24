package setup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWorkerMCPFullUnicodeReply(t *testing.T) {
	for _, encoding := range []string{"🚀", `\ud83d\ude80`} {
		t.Run(encoding, func(t *testing.T) {
			f := workerRig(t)
			root := t.TempDir()
			job := f.poll(t).Jobs[0]
			f.worker.Prepare = func(ctx context.Context, turn *Turn) (Prepared, error) {
				return fakeRun(func(ctx context.Context) error {
					ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
					defer cancel()
					tools, err := ServeTools(ctx, root, turn)
					if err != nil {
						return err
					}
					defer tools.Close()
					request := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"board_post_message","arguments":{"body":"` +
						strings.Repeat(encoding, 8192) + `"}}}` + "\n"
					var out bytes.Buffer
					if err := RelayTools(ctx, root, tools.Ref, strings.NewReader(request), &out); err != nil {
						return err
					}
					var response struct {
						Result *struct {
							IsError bool `json:"isError"`
						} `json:"result"`
					}
					if json.Unmarshal(out.Bytes(), &response) != nil || response.Result == nil || response.Result.IsError {
						return errors.New("missing acknowledgement for maximum length reply")
					}
					return nil
				}), nil
			}
			must(t, f.worker.Deliver(t.Context(), job))
			must(t, f.worker.Recover(t.Context()))
			if d := f.poll(t); len(d.Jobs) != 0 || d.Routes[0].Phase != "active" {
				t.Fatal("verification did not complete")
			}
			n := 0
			for _, m := range snapshot(t, f.c).Messages {
				if m.Body == strings.Repeat("🚀", 8192) {
					n++
				}
			}
			if n != 1 {
				t.Fatalf("expected one intact reply, got %d", n)
			}
		})
	}
}
