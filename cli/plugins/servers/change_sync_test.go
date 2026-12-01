package servers

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	pb "github.com/codyconfer/starlog/cli/internal/replicationpb"
	"github.com/codyconfer/starlog/cli/internal/timeline"
	"google.golang.org/protobuf/proto"
)

func TestSyncChangesHTTPExchangesBothDirections(t *testing.T) {
	ctx := context.Background()
	open := func() *timeline.SQLiteStore {
		t.Helper()
		s, err := timeline.OpenSQLite(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = s.Close() })
		return s
	}
	serverStore, clientStore := open(), open()
	if err := serverStore.SetTags(ctx, "old-item", []string{"server-tag"}); err != nil {
		t.Fatal(err)
	}
	if _, err := serverStore.AddComment(ctx, "old-item", "server note"); err != nil {
		t.Fatal(err)
	}
	if err := clientStore.SetTags(ctx, "old-item", []string{"client-tag"}); err != nil {
		t.Fatal(err)
	}
	if _, err := clientStore.AddComment(ctx, "old-item", "client note"); err != nil {
		t.Fatal(err)
	}
	clientID, err := clientStore.DeviceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	clientChanges, err := clientStore.Changes(ctx, clientID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	request := &pb.SyncChangesRequest{PeerId: clientID}
	for _, change := range clientChanges {
		request.Changes = append(request.Changes, encodeTagChange(change))
	}
	payload, err := proto.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	httpRequest := httptest.NewRequest(http.MethodPost, changesReplicationPath, bytes.NewReader(payload))
	httpRequest.Header.Set("Authorization", "Bearer secret")
	httpRequest.Header.Set("Content-Type", protobufType)
	response := httptest.NewRecorder()
	ReplicationHTTP{Store: serverStore, Token: "secret"}.Handler().ServeHTTP(response, httpRequest)
	if response.Code != http.StatusOK {
		t.Fatalf("status %d: %s", response.Code, response.Body.String())
	}
	var result pb.SyncChangesResponse
	if err := proto.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.AcceptedCursors) != 1 || result.AcceptedCursors[0].OriginId != clientID || result.AcceptedCursors[0].Sequence != 2 {
		t.Fatalf("unexpected ack: %#v", result.AcceptedCursors)
	}
	if len(result.Changes) != 2 || result.Changes[0].Tag != "server-tag" || result.Changes[1].TargetType != "comment" || result.Changes[1].Tag != "server note" {
		t.Fatalf("unexpected server changes: %#v", result.Changes)
	}
	// Simulate a lost response: replay the same operation IDs and verify the
	// server acknowledges safely without recording duplicate operations.
	replay := httptest.NewRecorder()
	handler := ReplicationHTTP{Store: serverStore, Token: "secret"}.Handler()
	handler.ServeHTTP(replay, httptest.NewRequest(http.MethodPost, changesReplicationPath, bytes.NewReader(payload)))
	if replay.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated replay status %d", replay.Code)
	}
	replayRequest := httptest.NewRequest(http.MethodPost, changesReplicationPath, bytes.NewReader(payload))
	replayRequest.Header.Set("Authorization", "Bearer secret")
	replayRequest.Header.Set("Content-Type", protobufType)
	replay = httptest.NewRecorder()
	handler.ServeHTTP(replay, replayRequest)
	if replay.Code != http.StatusOK {
		t.Fatalf("replay status %d: %s", replay.Code, replay.Body.String())
	}
	stored, err := serverStore.Changes(ctx, clientID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 {
		t.Fatalf("replay duplicated changes: %#v", stored)
	}
	incoming := make([]timeline.TagChange, 0, len(result.Changes))
	for _, wireChange := range result.Changes {
		change, err := decodeTagChange(wireChange)
		if err != nil {
			t.Fatal(err)
		}
		incoming = append(incoming, change)
	}
	if err := clientStore.ApplyRemoteChanges(ctx, incoming); err != nil {
		t.Fatal(err)
	}
	serverTags, err := serverStore.Tags(ctx, "old-item")
	if err != nil {
		t.Fatal(err)
	}
	clientTags, err := clientStore.Tags(ctx, "old-item")
	if err != nil {
		t.Fatal(err)
	}
	if len(serverTags) != 2 || serverTags[0] != "client-tag" || serverTags[1] != "server-tag" {
		t.Fatalf("server did not merge pushed tag: %#v", serverTags)
	}
	if len(clientTags) != 2 || clientTags[0] != "client-tag" || clientTags[1] != "server-tag" {
		t.Fatalf("client did not merge pulled tag: %#v", clientTags)
	}
	serverComments, err := serverStore.Comments(ctx, "old-item")
	if err != nil {
		t.Fatal(err)
	}
	clientComments, err := clientStore.Comments(ctx, "old-item")
	if err != nil {
		t.Fatal(err)
	}
	if len(serverComments) != 2 || len(clientComments) != 2 {
		t.Fatalf("comments did not sync both ways: server=%#v client=%#v", serverComments, clientComments)
	}
}
