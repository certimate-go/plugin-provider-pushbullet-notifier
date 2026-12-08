package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/certimate-go/certimate/pkg/plugin"
)

type accessConfig struct {
	Token  string `json:"token"`
	Device string `json:"device"`
}

func (*server) Process(ctx context.Context, req *plugin.Request, _ *slog.Logger) (*plugin.Result, error) {
	var access accessConfig
	if req.AccessConfigJSON != "" {
		if err := json.Unmarshal([]byte(req.AccessConfigJSON), &access); err != nil {
			return nil, errors.New("invalid notification access configuration")
		}
	}

	if strings.TrimSpace(access.Token) == "" {
		return nil, errors.New("token is required")
	}

	if err := notify(ctx, access, req.Notify.Subject, req.Notify.Message); err != nil {
		return nil, err
	}
	return &plugin.Result{Notify: &plugin.NotifyResult{}}, nil
}

func notify(ctx context.Context, access accessConfig, subject, message string) error {
	payload := map[string]string{"type": "note", "title": subject, "body": message}
	if access.Device != "" {
		payload["device_iden"] = access.Device
	}
	headers := http.Header{"Access-Token": {access.Token}}
	body, err := sendJSON(ctx, "https://api.pushbullet.com/v2/pushes", headers, payload)
	if err != nil {
		return err
	}
	var response struct {
		ID string `json:"iden"`
	}
	if err := json.Unmarshal(body, &response); err != nil || response.ID == "" {
		return errors.New("Pushbullet did not create the push")
	}
	return nil
}

func sendJSON(ctx context.Context, endpoint string, headers http.Header, payload any) ([]byte, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.New("failed to encode notification")
	}
	return send(ctx, http.MethodPost, endpoint, "application/json", bytes.NewReader(body), headers)
}

var client = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

func send(ctx context.Context, method, endpoint, contentType string, body io.Reader, headers http.Header) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, errors.New("invalid notification URL")
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}

	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("request to provider failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("provider returned HTTP %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	if err != nil {
		return nil, errors.New("failed to read provider response")
	}
	return data, nil
}
