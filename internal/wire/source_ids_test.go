package wire_test

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"spindle.local/spindle/internal/domain"
	"spindle.local/spindle/internal/lab"
	"spindle.local/spindle/internal/wire"
)

func TestNNTPPreservesOpaqueSourceIDs(t *testing.T) {
	news, err := lab.StartNews(filepath.Join(t.TempDir(), "news.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer news.Close()
	client := wire.NNTP{Endpoint: news.Endpoint()}
	article := domain.Article{ID: domain.ArticleID("source-ids", domain.NewID()), Subject: "Opaque source IDs", Author: "dev", Body: "Keep the server values intact.", Group: domain.Group, Origin: "resurrected", Time: time.Now(), SourceIDs: []string{"Ab/Cd+Ef==", "ab/Cd+Ef==", "short"}}
	if err = client.Post(t.Context(), article); err != nil {
		t.Fatal(err)
	}
	got, err := client.Article(t.Context(), article.ID)
	if err != nil || !reflect.DeepEqual(got.SourceIDs, article.SourceIDs) {
		t.Fatalf("opaque IDs changed: %v %v", got.SourceIDs, err)
	}
	article.SourceIDs = []string{"line\r\ninjection"}
	if err = client.Post(t.Context(), article); err == nil {
		t.Fatal("source ID header injection accepted")
	}
}
