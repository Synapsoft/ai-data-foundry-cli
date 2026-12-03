package ops

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Synapsoft/ai-data-foundry-cli/internal/api"
)

// categoryFake is a stub that only knows category list and create. afterPost replaces the list after a POST.
type categoryFake struct {
	mu         sync.Mutex
	list       string
	afterPost  string
	postStatus int
	posts      int
}

func (f *categoryFake) start(t *testing.T) *api.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path != "/api/v1/projects/P1/categories" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(f.list))
		case http.MethodPost:
			f.posts++
			if f.afterPost != "" {
				f.list = f.afterPost
			}
			w.WriteHeader(f.postStatus)
			if f.postStatus == http.StatusCreated {
				_, _ = w.Write([]byte(`{"id":9,"key":"cat_new00001","name":"계약서","description":null,"deleted":false}`))
				return
			}
			_, _ = w.Write([]byte(`{"statusCode":400,"message":"x"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return api.New(srv.URL, "k", 5*time.Second, false)
}

const existingContract = `[{"id":3,"key":"cat_tq9pb3i1","name":"계약서","description":null,"deleted":false}]`

func TestCreateCategoryCreatesWhenNameIsFree(t *testing.T) {
	f := &categoryFake{list: `[]`, postStatus: http.StatusCreated}
	cat, err := CreateCategory(context.Background(), f.start(t), "P1", "  계약서 ", "")
	if err != nil || cat.Key != "cat_new00001" || f.posts != 1 {
		t.Fatalf("must create: %+v %v posts=%d", cat, err, f.posts)
	}
}

func TestCreateCategoryDuplicateDoesNotPost(t *testing.T) {
	f := &categoryFake{list: existingContract, postStatus: http.StatusCreated}
	_, err := CreateCategory(context.Background(), f.start(t), "P1", "계약서", "")
	var exists *CategoryExistsError
	if !errors.As(err, &exists) || exists.Category.Key != "cat_tq9pb3i1" {
		t.Fatalf("must be a CategoryExistsError carrying the existing key: %v", err)
	}
	if !strings.Contains(err.Error(), "cat_tq9pb3i1") {
		t.Errorf("message must include the existing key: %v", err)
	}
	if f.posts != 0 {
		t.Errorf("must not POST on a duplicate: %d", f.posts)
	}
}

func TestCreateCategoryRaceReportsExisting(t *testing.T) {
	f := &categoryFake{list: `[]`, afterPost: existingContract, postStatus: http.StatusBadRequest}
	_, err := CreateCategory(context.Background(), f.start(t), "P1", "계약서", "")
	var exists *CategoryExistsError
	if !errors.As(err, &exists) || exists.Category.Key != "cat_tq9pb3i1" {
		t.Fatalf("if it appears in the list after a POST 400, it must be a CategoryExistsError: %v", err)
	}
}

func TestCreateCategoryOtherBadRequestPassesThrough(t *testing.T) {
	f := &categoryFake{list: `[]`, postStatus: http.StatusBadRequest}
	_, err := CreateCategory(context.Background(), f.start(t), "P1", "계약서", "")
	var exists *CategoryExistsError
	if errors.As(err, &exists) || !api.IsBadRequest(err) {
		t.Fatalf("if the name is not in the list, the original 400 must be returned: %v", err)
	}
}

func TestCreateCategoryRejectsBlankName(t *testing.T) {
	f := &categoryFake{list: `[]`, postStatus: http.StatusCreated}
	if _, err := CreateCategory(context.Background(), f.start(t), "P1", "  ", ""); err == nil || f.posts != 0 {
		t.Fatalf("an empty name must be rejected without sending: %v posts=%d", err, f.posts)
	}
}

func TestFindCategoryByKey(t *testing.T) {
	f := &categoryFake{list: existingContract}
	client := f.start(t)
	cat, err := FindCategoryByKey(context.Background(), client, "P1", "cat_tq9pb3i1")
	if err != nil || cat.ID != 3 {
		t.Fatalf("must find it: %+v %v", cat, err)
	}
	if _, err := FindCategoryByKey(context.Background(), client, "P1", "cat_missing0"); !errors.Is(err, ErrCategoryNotFound) || !strings.Contains(err.Error(), "cat_missing0") {
		t.Fatalf("if missing, ErrCategoryNotFound carrying the key: %v", err)
	}
}
