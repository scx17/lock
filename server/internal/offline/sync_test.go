package offline

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"quizlock.local/server/internal/catalog"
	"quizlock.local/server/internal/device"
	"quizlock.local/server/internal/license"
	"quizlock.local/server/internal/quiz"
	"quizlock.local/server/internal/starter"
	"quizlock.local/server/internal/storage"
	"quizlock.local/server/internal/web"
)

func TestOfflineReconnectUpdatesAndUploadsExactlyOnce(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := starter.Import(ctx, store); err != nil {
		t.Fatal(err)
	}
	website, err := web.New(store, slog.New(slog.NewTextHandler(io.Discard, nil)), false)
	if err != nil {
		t.Fatal(err)
	}
	website.Licenses.Verifier = license.Verifier{PublicKey: testLicensePublic}
	server := httptest.NewServer(website.Handler())
	defer server.Close()
	devices := device.Service{Store: store}
	invite, err := devices.Invite(ctx, "离线客户端", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	e, c := openTest(t)
	if err := e.Configure(ctx, Configuration{Network: Network{ServerURL: server.URL, RegistrationCode: invite.Code}}); err != nil {
		t.Fatal(err)
	}
	e.Tick(ctx)
	c.advance(300 * time.Second)
	e.Tick(ctx)
	game := status(t, e)
	current, err := e.Current(ctx, game.Token)
	if err != nil || current.Question == nil {
		t.Fatal("到点没有出题", current, err)
	}
	if _, err := e.Answer(ctx, game.Token, quiz.AnswerInput{RequestID: "offline-wrong", AssignmentID: current.AssignmentID, ChoiceIDs: []string{"X"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Answer(ctx, game.Token, correctAnswer(t, e, "offline-correct")); err != nil {
		t.Fatal(err)
	}
	if err := e.Heartbeat(ctx, "test"); err != nil {
		t.Fatal("首次重连", err)
	}
	if err := e.Upload(ctx); err != nil {
		t.Fatal("起步题离线补报", err)
	}
	if err := e.Upload(ctx); err != nil {
		t.Fatal(err)
	}
	statistics, err := (&quiz.Service{Store: store}).Statistics(ctx, e.state.DeviceID, 1)
	if err != nil || statistics.Summary.Attempts != 2 || statistics.Summary.WrongAnswers != 1 {
		t.Fatal("离线作答补报计数错误", statistics, err)
	}
	if err := e.Download(ctx); err != nil {
		t.Fatal("首次增量", err)
	}
	cursor, _, err := e.Cursor(ctx)
	if err != nil || cursor.Epoch == "builtin" || cursor.Revision != 8 {
		t.Fatal(cursor, err)
	}
	if _, err := store.DB.Exec("UPDATE questions SET prompt=prompt||' 请认真作答。' WHERE id='builtin-math-001'"); err != nil {
		t.Fatal(err)
	}
	delta, err := catalog.Changes(ctx, store, cursor, 0)
	if err != nil || len(delta.Items) != 1 || delta.Reset {
		t.Fatal("修改未形成单条增量", delta, err)
	}
	if err := e.ApplyDelta(ctx, delta); err != nil {
		t.Fatal(err)
	}
	if err := e.ApplyDelta(ctx, delta); err != nil {
		t.Fatal("重复增量非幂等", err)
	}
	if _, err := store.DB.Exec("UPDATE questions SET status='withdrawn' WHERE id='builtin-math-002'"); err != nil {
		t.Fatal(err)
	}
	if err := e.Download(ctx); err != nil {
		t.Fatal(err)
	}
	if status(t, e).QuestionCount != 7 {
		t.Fatal("撤回未从缓存移除")
	}
	if err := e.Heartbeat(ctx, "test"); err != nil {
		t.Fatal(err)
	}
	reported, err := devices.Get(ctx, e.state.DeviceID)
	if err != nil || !reported.Online || reported.Client == nil || reported.Client.QuestionCount != 7 || reported.Client.PendingAnswers != 0 {
		t.Fatal("后台未显示真实客户端状态", reported, err)
	}
	c.advance(30 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Restored(ctx, game.CycleID); err != nil {
		t.Fatal(err)
	}
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	server.Close()
	c.advance(20 * time.Second)
	if err := e.Heartbeat(ctx, "test"); err == nil {
		t.Fatal("关闭服务器后仍报告成功")
	}
	if status(t, e).Connected {
		t.Fatal("离线仍显示在线")
	}
	c.advance(580 * time.Second)
	if err := e.Tick(ctx); err != nil {
		t.Fatal(err)
	}
	offlineGame := status(t, e)
	if _, err := e.Answer(ctx, offlineGame.Token, correctAnswer(t, e, "still-offline")); err != nil {
		t.Fatal("服务器断开后不能独立答题", err)
	}
}

func TestPartialCatalogIsAtomicAndEmptyServerDoesNotReseed(t *testing.T) {
	e, _ := openTest(t)
	ctx := context.Background()
	cursor, _, _ := e.Cursor(ctx)
	items, _ := starter.Questions()
	q := items[0]
	q.ID = "remote-only"
	raw, _ := json.Marshal(q)
	first := catalog.Change{Revision: 1, QuestionID: q.ID, Question: &q, ContentDigest: catalog.Digest(raw)}
	first.ChainDigest = catalog.Chain("", first)
	delta := catalog.Delta{Cursor: catalog.Cursor{Epoch: "new", Revision: 1, Digest: first.ChainDigest}, Requested: cursor, Through: 2, Reset: true, Items: []catalog.Change{first}}
	if err := e.ApplyDelta(ctx, delta); err != nil {
		t.Fatal(err)
	}
	if status(t, e).QuestionCount != 8 {
		t.Fatal("不完整更新替换了可用题库")
	}
	staged, through, err := e.Cursor(ctx)
	if err != nil || through != 2 || staged.Revision != 1 {
		t.Fatal("暂存游标未保留", staged, through, err)
	}
	second := catalog.Change{Revision: 2, QuestionID: "does-not-exist", Deleted: true, ContentDigest: catalog.Digest([]byte("null"))}
	second.ChainDigest = catalog.Chain(first.ChainDigest, second)
	finish := catalog.Delta{Cursor: catalog.Cursor{Epoch: "new", Revision: 2, Digest: second.ChainDigest}, Requested: staged, Through: 2, Complete: true, Items: []catalog.Change{second}}
	bad := finish
	bad.Digest = "tampered"
	if err := e.ApplyDelta(ctx, bad); err == nil {
		t.Fatal("错误摘要未拒绝")
	}
	if status(t, e).QuestionCount != 8 {
		t.Fatal("失败更新损坏原缓存")
	}
	if err := e.ApplyDelta(ctx, finish); err != nil {
		t.Fatal(err)
	}
	if status(t, e).QuestionCount != 1 {
		t.Fatal("完成后未原子切换")
	}
	if err := e.ApplyDelta(ctx, delta); err == nil {
		t.Fatal("旧响应回退了新缓存")
	}
	active, _, _ := e.Cursor(ctx)
	empty := catalog.Delta{Cursor: catalog.Cursor{Epoch: "empty"}, Requested: active, Reset: true, Complete: true, Items: []catalog.Change{}}
	if err := e.ApplyDelta(ctx, empty); err != nil {
		t.Fatal(err)
	}
	if status(t, e).QuestionCount != 0 {
		t.Fatal("空远端错误回退到内置题库")
	}
}
