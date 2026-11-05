package license

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"quizlock.local/server/internal/storage"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return &Service{Store: store, Verifier: Verifier{PublicKey: public}, PrivateKey: private}
}

func TestFourTermsCalendarAndSignedCode(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	zone := time.FixedZone("北京时间", 8*60*60)
	at := time.Date(2026, 1, 31, 10, 30, 0, 0, zone)
	for i, term := range []string{"month_1", "month_6", "year_1", "perpetual"} {
		machine := MachineHash(term)
		in := IssueInput{OperationID: term, MachineID: machine, Term: term}
		item, err := s.Issue(ctx, in, at)
		if err != nil {
			t.Fatal(err)
		}
		claims, err := s.Verifier.Verify(" \n" + item.Code + "\r\n")
		if err != nil || claims.Term != term || !Evaluate(claims, machine, at).Authorized {
			t.Fatal("离线签名验证失败", term, err)
		}
		if i == 0 && !claims.ExpiresAt.Equal(time.Date(2026, 2, 28, 10, 30, 0, 0, zone)) {
			t.Fatal("月底被溢出到下月", claims.ExpiresAt)
		}
		if term == "perpetual" {
			if claims.ExpiresAt != nil || !Evaluate(claims, machine, time.Time{}).Authorized {
				t.Fatal("永久授权依赖系统日期")
			}
		} else if Evaluate(claims, machine, *claims.ExpiresAt).Authorized {
			t.Fatal("到期边界仍有效")
		}
		if Evaluate(claims, MachineHash("another"), at).Authorized {
			t.Fatal("异机使用授权成功")
		}
		parts := strings.Split(item.Code, ".")
		parts[1] = "A" + parts[1][1:]
		if _, err := s.Verifier.Verify(strings.Join(parts, ".")); err == nil {
			t.Fatal("篡改内容未拒绝")
		}
	}
	if got := AddMonths(time.Date(2024, 2, 29, 0, 0, 0, 0, zone), 12); !got.Equal(time.Date(2025, 2, 28, 0, 0, 0, 0, zone)) {
		t.Fatal("闰年顺延错误", got)
	}
}

func TestRenewalIdempotenceAndConcurrentPreview(t *testing.T) {
	s := newTestService(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	in := IssueInput{OperationID: "first", MachineID: MachineHash("renew"), Term: "month_1"}
	first, err := s.Issue(ctx, in, now)
	if err != nil {
		t.Fatal(err)
	}
	base, err := s.Preview(ctx, in, now.Add(time.Hour))
	if err != nil || base.BaseLicenseID != first.LicenseID || !base.Renewal || !base.ExpiresAt.Equal(AddMonths(*first.ExpiresAt, 1)) {
		t.Fatal(base, err)
	}
	var group sync.WaitGroup
	results := make(chan error, 2)
	for _, op := range []string{"renew-a", "renew-b"} {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := s.Issue(ctx, IssueInput{OperationID: op, MachineID: in.MachineID, Term: "month_6", ExpectedLicenseID: first.LicenseID}, now.Add(time.Hour))
			results <- err
		}()
	}
	group.Wait()
	close(results)
	passed, conflicts := 0, 0
	for err := range results {
		if err == nil {
			passed++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if passed != 1 || conflicts != 1 {
		t.Fatal("并发续期重复增加期限", passed, conflicts)
	}
	replay, err := s.Issue(ctx, in, now.Add(2*time.Hour))
	if err != nil || replay.Code != first.Code {
		t.Fatal("重复操作没有返回原码", err)
	}
	in.Term = "perpetual"
	if _, err := s.Issue(ctx, in, now); !errors.Is(err, ErrConflict) {
		t.Fatal("同操作号不同正文未冲突", err)
	}
	latest, _ := s.Preview(ctx, in, now.AddDate(2, 0, 0))
	permanent, err := s.Issue(ctx, IssueInput{OperationID: "forever", MachineID: in.MachineID, Term: "perpetual", ExpectedLicenseID: latest.BaseLicenseID}, now.AddDate(2, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Issue(ctx, IssueInput{OperationID: "downgrade", MachineID: in.MachineID, Term: "month_1", ExpectedLicenseID: permanent.LicenseID}, now.AddDate(2, 0, 0)); err == nil {
		t.Fatal("永久授权被降级")
	}
}

func TestPrepareKeysPreservesPrivateKey(t *testing.T) {
	directory := t.TempDir()
	private, public := filepath.Join(directory, "private.pem"), filepath.Join(directory, "public.txt")
	if err := PrepareKeys(private, public); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(private)
	if err := PrepareKeys(private, public); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(private)
	if string(before) != string(after) {
		t.Fatal("重复准备更换了发行私钥")
	}
	if _, err := LoadPrivateKey(private); err != nil {
		t.Fatal(err)
	}
}
