package servers

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	pb "github.com/codyconfer/starlog/cli/internal/replicationpb"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"github.com/quic-go/quic-go/http3"
	"google.golang.org/protobuf/proto"
)

func ListActions(ctx context.Context, endpoint, token string, tlsConfig *tls.Config) ([]timeline.ActionDescriptor, error) {
	var response pb.ListActionsResponse
	if err := callAction(ctx, endpoint, token, listActionsPath, tlsConfig, &pb.ListActionsRequest{}, &response); err != nil {
		return nil, err
	}
	out := make([]timeline.ActionDescriptor, 0, len(response.Actions))
	for _, a := range response.Actions {
		out = append(out, timeline.ActionDescriptor{ConnectorID: a.GetConnectorId(), ID: a.GetActionId(), Label: a.GetLabel(), Kind: a.GetKind()})
	}
	return out, nil
}

// InvokeAction sends a single request; it never retries an ambiguous failure.
func InvokeAction(ctx context.Context, endpoint, token, connectorID, actionID, itemID string, tlsConfig *tls.Config) error {
	return callAction(ctx, endpoint, token, invokeActionPath, tlsConfig, &pb.InvokeActionRequest{
		ConnectorId: connectorID, ActionId: actionID, ItemId: itemID,
	}, &pb.InvokeActionResponse{})
}

func callAction(ctx context.Context, endpoint, token, path string, tlsConfig *tls.Config, input, output proto.Message) error {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("action endpoint must be an HTTPS origin")
	}
	if token == "" {
		return fmt.Errorf("action token is required")
	}
	u.Path = path
	body, err := proto.Marshal(input)
	if err != nil {
		return err
	}
	if len(body) > maxActionRequest {
		return fmt.Errorf("action request too large")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", protobufType)
	transport := &http3.Transport{TLSClientConfig: tlsConfig}
	defer transport.Close()
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return actionResponseError(path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("action server returned HTTP %d", resp.StatusCode)
		if resp.StatusCode >= 500 {
			return actionResponseError(path, err)
		}
		return err
	}
	if !isProtobuf(resp.Header.Get("Content-Type")) {
		return actionResponseError(path, fmt.Errorf("expected protobuf response"))
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, maxActionResponse+1))
	if err != nil {
		return actionResponseError(path, err)
	}
	if len(body) > maxActionResponse || proto.Unmarshal(body, output) != nil {
		return actionResponseError(path, fmt.Errorf("invalid action response"))
	}
	return nil
}

func actionResponseError(path string, err error) error {
	if path == invokeActionPath {
		return fmt.Errorf("action outcome may be unknown: %w", err)
	}
	return err
}
