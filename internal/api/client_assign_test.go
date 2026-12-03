package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const assignTestRow = `{"pageId":101,"reviewerId":"u1","approverId":"u2","assignedAt":"a","updatedAt":"b"}`

func TestListAssignments(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, 0, `[{"pageId":101,"reviewerId":"u1","approverId":null,"pageNum":3,"state":"DONE"}]`)
	res, err := c.ListAssignments(context.Background(), "P1", 7, "reviewer")
	if err != nil || got.path != "/api/v1/projects/P1/documents/7/assignments" || got.query != "role=reviewer" ||
		*res.Items[0].PageNum != 3 || res.Items[0].ApproverID != nil || res.Items[0].State != "DONE" {
		t.Errorf("list: %+v %+v %v", got, res, err)
	}
}

func TestAssignmentWritesPickRoute(t *testing.T) {
	var got capture
	ctx := context.Background()
	one := jsonServer(t, &got, http.StatusCreated, assignTestRow)
	res, err := one.AssignPages(ctx, "P1", 7, []int64{1}, "u1", "u2")
	if err != nil || got.method != http.MethodPost || got.path != "/api/v1/projects/P1/documents/7/assignments/pages/1" ||
		got.body != `{"approverId":"u2","reviewerId":"u1"}` || len(res.Items) != 1 || res.Items[0].PageID != 101 {
		t.Errorf("single assign: %+v %+v %v", got, res, err)
	}
	many := jsonServer(t, &got, http.StatusCreated, `[`+assignTestRow+`,`+assignTestRow+`]`)
	res, err = many.AssignPages(ctx, "P1", 7, []int64{1, 2}, "u1", "u2")
	if err != nil || got.path != "/api/v1/projects/P1/documents/7/assignments/bulk" || got.body != `{"approverId":"u2","pageNums":[1,2],"reviewerId":"u1"}` || len(res.Items) != 2 {
		t.Errorf("bulk assign: %+v %v", got, err)
	}
	u := "u3"
	if _, err = one.UpdateAssignments(ctx, "P1", 7, []int64{1}, nil, &u); err != nil || got.method != http.MethodPatch ||
		got.path != "/api/v1/projects/P1/documents/7/assignments/pages/1" || got.body != `{"approverId":"u3"}` {
		t.Errorf("single update: %+v %v", got, err)
	}
	if _, err = many.UpdateAssignments(ctx, "P1", 7, []int64{1, 2}, &u, nil); err != nil ||
		got.path != "/api/v1/projects/P1/documents/7/assignments/bulk" || got.body != `{"pageNums":[1,2],"reviewerId":"u3"}` {
		t.Errorf("bulk update: %+v %v", got, err)
	}
	if _, err = many.ReplaceAssignments(ctx, "P1", 7, []int64{4}, "u1", "u2"); err != nil || got.method != http.MethodPost ||
		got.path != "/api/v1/projects/P1/documents/7/assignments/bulk/replace" || got.body != `{"approverId":"u2","pageNums":[4],"reviewerId":"u1"}` {
		t.Errorf("replace: %+v %v", got, err)
	}
}

func TestApplyAssignments(t *testing.T) {
	var got capture
	c := jsonServer(t, &got, http.StatusCreated, `{"success":true,"saved":2,"message":"m"}`)
	v := "u2"
	res, err := c.ApplyAssignments(context.Background(), "P1", 7, []AssignmentItem{{1, "u1", &v}, {2, "u1", nil}})
	if err != nil || got.path != "/api/v1/projects/P1/documents/7/assignments/bulk/apply" || res.Saved != 2 ||
		got.body != `{"assignments":[{"pageNum":1,"reviewerId":"u1","approverId":"u2"},{"pageNum":2,"reviewerId":"u1"}]}` {
		t.Errorf("apply: %+v %+v %v", got, res, err)
	}
}

func TestAssignmentErrors(t *testing.T) {
	var got capture
	var ae *APIError
	_, err := jsonServer(t, &got, http.StatusForbidden, `{"message":"검토가 활성화되지 않은 문서입니다."}`).AssignPages(context.Background(), "P1", 7, []int64{1}, "u1", "u2")
	if !errors.As(err, &ae) || ae.Status != http.StatusForbidden || !strings.Contains(ae.Message, "aidf project access") || strings.Contains(ae.Message, "검토가") {
		t.Errorf("403: %v", err)
	}
	_, err = jsonServer(t, &got, http.StatusBadRequest, `{"errorCode":"SAME_REVIEWER_APPROVER","message":"x","invalidPages":[1]}`).ApplyAssignments(context.Background(), "P1", 7, nil)
	if !errors.As(err, &ae) || ae.Status != http.StatusBadRequest || ae.Code != "SAME_REVIEWER_APPROVER" || !strings.Contains(ae.Message, "different people") {
		t.Errorf("400: %v", err)
	}
}
