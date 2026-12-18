package handler_test

import (
	"testing"

	. "github.com/l1jgo/server/internal/handler"
)

func TestDialogDispatchWithoutNpc(t *testing.T) {
	deps := newServerDeps(t)
	p, sess := newPlayer(t, deps, 9001, "對話者")
	const missing = 987654
	if TryDispatchTalk(sess, p, missing, deps) {
		t.Error("找不到 NPC 不可視為已處理")
	}
	if TryDispatchAction(sess, p, missing, "anything", deps) {
		t.Error("找不到 NPC 不可視為已處理")
	}
	if TryDispatchTalk(nil, p, missing, deps) || TryDispatchTalk(sess, nil, missing, deps) || TryDispatchTalk(sess, p, missing, nil) {
		t.Error("缺少參數不可視為已處理")
	}
}
