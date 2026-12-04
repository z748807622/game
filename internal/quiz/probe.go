package quiz

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const aiProbeTimeout = 3 * time.Second

// AIProbeResult 是启动时对 DeepSeek 鉴权/连通性的探测结果。
type AIProbeResult struct {
	OK           bool
	StatusCode   int
	Models       []string
	ModelFound   bool
	ErrorMessage string
}

func (r AIProbeResult) Err() error {
	if r.OK || r.ErrorMessage == "" {
		return nil
	}
	return fmt.Errorf("%s", r.ErrorMessage)
}

// ProbeAI 调用 GET /models 验证 API Key 和网络是否可用。
// 探测失败不会阻止服务启动，实际出题请求仍会尝试 AI 并回退固定题库。
func ProbeAI(ctx context.Context, cfg AIConfig) AIProbeResult {
	cfg.normalize()
	if strings.TrimSpace(cfg.APIKey) == "" {
		return AIProbeResult{ErrorMessage: "DEEPSEEK_API_KEY is empty"}
	}

	probeCtx, cancel := context.WithTimeout(ctx, aiProbeTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, cfg.BaseURL+"/models", nil)
	if err != nil {
		return AIProbeResult{ErrorMessage: "build probe request: " + err.Error()}
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "game-together-quiz/1.0")

	client := &http.Client{Timeout: aiProbeTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return AIProbeResult{ErrorMessage: "probe request: " + err.Error()}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return AIProbeResult{StatusCode: resp.StatusCode, ErrorMessage: "read probe response: " + err.Error()}
	}
	if resp.StatusCode != http.StatusOK {
		return AIProbeResult{
			StatusCode:   resp.StatusCode,
			ErrorMessage: fmt.Sprintf("models status %d: %s", resp.StatusCode, truncate(strings.TrimSpace(string(raw)), 200)),
		}
	}

	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return AIProbeResult{StatusCode: resp.StatusCode, ErrorMessage: "decode models: " + err.Error()}
	}

	models := make([]string, 0, len(body.Data))
	modelFound := false
	for _, model := range body.Data {
		if model.ID == "" {
			continue
		}
		models = append(models, model.ID)
		if model.ID == cfg.Model {
			modelFound = true
		}
	}
	return AIProbeResult{
		OK:         true,
		StatusCode: resp.StatusCode,
		Models:     models,
		ModelFound: modelFound,
	}
}
