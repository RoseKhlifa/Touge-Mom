package questionbank

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"educoder-cli/internal/problem"
)

func skipReceiptTestRecord() CollectionReceipt {
	return CollectionReceipt{
		Fingerprint: problem.HashContent("skipped challenge metadata"),
		VerifiedAt:  time.Date(2026, 12, 15, 8, 0, 0, 987654321, time.UTC),
		Skip:        "objective_media_content_unproven",
		Unconfirmed: true,
	}
}

// A skip receipt records why reading a level collected nothing; it refers to
// no evidence, and a level's receipt may change between the two kinds.
func TestCollectionSkipReceipts(t *testing.T) {
	ctx := context.Background()
	s, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	owner := "platform:" + strings.Repeat("d", 32)
	skip := skipReceiptTestRecord()
	if err = s.PutCollectionReceipt(ctx, owner, "course", 1, 2, skip); err != nil {
		t.Fatal(err)
	}
	plain := skip
	plain.Skip, plain.Unconfirmed = "terminal_submitted_script_unobservable", false
	if err = s.PutCollectionReceipt(ctx, owner, "course", 1, 3, plain); err != nil {
		t.Fatal(err)
	}
	got, err := s.CollectionReceipts(ctx, owner, "course", 1)
	if err != nil || len(got) != 2 || got[2].Skip != skip.Skip || !got[2].Unconfirmed || !got[2].VerifiedAt.Equal(skip.VerifiedAt) || got[2].Questions != 0 ||
		got[3].Skip != plain.Skip || got[3].Unconfirmed {
		t.Fatalf("skip receipts: %+v %v", got, err)
	}
	answer := receiptTestRecord(receiptTestAnswer(t, s))
	if err = s.PutCollectionReceipt(ctx, owner, "course", 1, 2, answer); err != nil {
		t.Fatal(err)
	}
	if got, err = s.CollectionReceipts(ctx, owner, "course", 1); err != nil || got[2].Skip != "" || got[2].Unconfirmed || got[2].Questions != 1 {
		t.Fatalf("an answer did not replace the skip: %+v %v", got[2], err)
	}
	if err = s.PutCollectionReceipt(ctx, owner, "course", 1, 2, skip); err != nil {
		t.Fatal(err)
	}
	if got, err = s.CollectionReceipts(ctx, owner, "course", 1); err != nil || got[2].Skip != skip.Skip || len(got[2].ObjectiveAnswerIDs) != 0 || got[2].Questions != 0 {
		t.Fatalf("a skip did not replace the answer: %+v %v", got[2], err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*CollectionReceipt)
	}{
		{"unconfirmed without a reason", func(r *CollectionReceipt) { r.Skip = "" }},
		{"reason with capitals", func(r *CollectionReceipt) { r.Skip = "Objective_media" }},
		{"reason with a dash", func(r *CollectionReceipt) { r.Skip = "objective-media" }},
		{"reason too long", func(r *CollectionReceipt) { r.Skip = strings.Repeat("a", 65) }},
		{"questions", func(r *CollectionReceipt) { r.Questions = 1 }},
		{"answers", func(r *CollectionReceipt) { r.ObjectiveAnswerIDs = []int64{answer.ObjectiveAnswerIDs[0]} }},
		{"code", func(r *CollectionReceipt) { r.CodeCandidateID = 1 }},
		{"no fingerprint", func(r *CollectionReceipt) { r.Fingerprint = "" }},
		{"no time", func(r *CollectionReceipt) { r.VerifiedAt = time.Time{} }},
	} {
		bad := skip
		test.mutate(&bad)
		if err = s.PutCollectionReceipt(ctx, owner, "course", 1, 4, bad); err == nil {
			t.Fatalf("%s: invalid skip receipt accepted", test.name)
		}
	}
}

// A homework checkpoint belongs to one homework of one account and keeps its
// row digest, time and level count until it is replaced or dropped.
func TestCollectionHomeworkCheckpoints(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bank.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	owner := strings.Repeat("e", 64)
	if _, ok, err := s.CollectionHomework(ctx, owner, "course", 1); err != nil || ok {
		t.Fatalf("checkpoint before any: ok=%v err=%v", ok, err)
	}
	h := CollectionHomework{Digest: problem.HashContent("row"), VerifiedAt: time.Date(2026, 12, 15, 9, 0, 0, 123, time.UTC), Levels: 3}
	for _, scope := range []struct {
		owner, course string
		homework      int64
	}{{owner, "course", 1}, {strings.Repeat("f", 64), "course", 1}, {owner, "other", 1}, {owner, "course", 2}} {
		if err = s.PutCollectionHomework(ctx, scope.owner, scope.course, scope.homework, h); err != nil {
			t.Fatal(err)
		}
	}
	next := CollectionHomework{Digest: problem.HashContent("changed row"), VerifiedAt: h.VerifiedAt.Add(time.Minute), Levels: 0}
	if err = s.PutCollectionHomework(ctx, owner, "course", 1, next); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, ok, err := s.CollectionHomework(ctx, owner, "course", 1)
	if err != nil || !ok || got != next {
		t.Fatalf("replaced checkpoint: %+v ok=%v err=%v", got, ok, err)
	}
	if err = s.DeleteCollectionHomework(ctx, owner, "course", 1); err != nil {
		t.Fatal(err)
	}
	if _, ok, err = s.CollectionHomework(ctx, owner, "course", 1); err != nil || ok {
		t.Fatalf("deleted checkpoint remains: ok=%v err=%v", ok, err)
	}
	for _, scope := range []struct {
		owner, course string
		homework      int64
	}{{strings.Repeat("f", 64), "course", 1}, {owner, "other", 1}, {owner, "course", 2}} {
		if got, ok, err = s.CollectionHomework(ctx, scope.owner, scope.course, scope.homework); err != nil || !ok || got != h {
			t.Fatalf("checkpoint of %+v changed: %+v ok=%v err=%v", scope, got, ok, err)
		}
	}
	for name, bad := range map[string]CollectionHomework{
		"digest":         {Digest: "row", VerifiedAt: h.VerifiedAt, Levels: 1},
		"negative count": {Digest: h.Digest, VerifiedAt: h.VerifiedAt, Levels: -1},
		"no time":        {Digest: h.Digest, Levels: 1},
	} {
		if err = s.PutCollectionHomework(ctx, owner, "course", 3, bad); err == nil {
			t.Fatalf("%s: invalid checkpoint accepted", name)
		}
	}
	for _, scope := range []struct {
		owner, course string
		homework      int64
	}{{"user@example.test", "course", 1}, {owner, "", 1}, {owner, "../course", 1}, {owner, "course", 0}} {
		if _, _, err = s.CollectionHomework(ctx, scope.owner, scope.course, scope.homework); err == nil {
			t.Fatalf("invalid query scope accepted: %+v", scope)
		}
		if err = s.PutCollectionHomework(ctx, scope.owner, scope.course, scope.homework, h); err == nil {
			t.Fatalf("invalid write scope accepted: %+v", scope)
		}
		if err = s.DeleteCollectionHomework(ctx, scope.owner, scope.course, scope.homework); err == nil {
			t.Fatalf("invalid delete scope accepted: %+v", scope)
		}
	}
}

// A bank made before skip receipts gains their columns when it opens, and its
// receipts read as the answer receipts they are.
func TestCollectionReceiptsMigrateToSkipReceipts(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bank.sqlite")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	owner := strings.Repeat("a", 64)
	answer := receiptTestRecord(receiptTestAnswer(t, s))
	if err = s.PutCollectionReceipt(ctx, owner, "course", 1, 2, answer); err != nil {
		t.Fatal(err)
	}
	for _, column := range []string{"skip_reason", "unconfirmed"} {
		if _, err = s.db.ExecContext(ctx, `ALTER TABLE collection_receipts DROP COLUMN `+column); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.db.ExecContext(ctx, `DROP TABLE collection_homeworks`); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	got, err := s.CollectionReceipts(ctx, owner, "course", 1)
	if err != nil || len(got) != 1 || got[2].Skip != "" || got[2].Unconfirmed || got[2].Questions != 1 {
		t.Fatalf("old receipt: %+v %v", got, err)
	}
	if err = s.PutCollectionReceipt(ctx, owner, "course", 1, 3, skipReceiptTestRecord()); err != nil {
		t.Fatal(err)
	}
	if err = s.PutCollectionHomework(ctx, owner, "course", 1, CollectionHomework{Digest: problem.HashContent("row"), VerifiedAt: time.Now(), Levels: 2}); err != nil {
		t.Fatal(err)
	}
	if got, err = s.CollectionReceipts(ctx, owner, "course", 1); err != nil || len(got) != 2 || got[3].Skip == "" {
		t.Fatalf("receipts after migration: %+v %v", got, err)
	}
}
