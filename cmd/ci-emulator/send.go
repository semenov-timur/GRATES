package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"grates/internal/emulator"
)

// sender отправляет отчёты в POST /api/v1/reports.
type sender struct {
	url  string
	http *http.Client
}

func newSender(baseURL string, c *http.Client) *sender {
	return &sender{url: baseURL + "/api/v1/reports", http: c}
}

// sendResult — что ответил сервис на один отчёт.
type sendResult struct {
	status  int
	runID   int64
	verdict string
	errCode string
	errMsg  string
}

func (r sendResult) String() string {
	switch r.status {
	case http.StatusCreated:
		return fmt.Sprintf("%d  вердикт %-6s run_id=%d", r.status, r.verdict, r.runID)
	case http.StatusConflict:
		return fmt.Sprintf("%d  уже принят ранее  run_id=%d", r.status, r.runID)
	default:
		return fmt.Sprintf("%d  ошибка %s: %s", r.status, r.errCode, r.errMsg)
	}
}

// apiResponse объединяет поля ответа 201 и ответа с ошибкой.
type apiResponse struct {
	RunID   int64  `json:"run_id"`
	Verdict string `json:"verdict"`
	Error   *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// send возвращает ошибку только если ответа нет совсем (сеть, отмена);
// любой HTTP-ответ, в том числе 4xx/5xx, — это результат, а не ошибка.
func (s *sender) send(ctx context.Context, rep emulator.Report) (sendResult, error) {
	body, err := json.Marshal(rep)
	if err != nil {
		return sendResult{}, fmt.Errorf("кодирование отчёта: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return sendResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.http.Do(req)
	if err != nil {
		return sendResult{}, fmt.Errorf("отправка отчёта: %w", err)
	}
	defer resp.Body.Close()

	res := sendResult{status: resp.StatusCode}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return sendResult{}, fmt.Errorf("чтение ответа: %w", err)
	}
	var parsed apiResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		res.errCode, res.errMsg = "not_json", string(bytes.TrimSpace(raw))
		return res, nil
	}
	res.runID, res.verdict = parsed.RunID, parsed.Verdict
	if parsed.Error != nil {
		res.errCode, res.errMsg = parsed.Error.Code, parsed.Error.Message
	}
	return res, nil
}
