package main

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"go.temporal.io/api/serviceerror"
)

func TestWorkflowStartErrorStatusDistinguishesUnknownFromRejected(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{&serviceerror.WorkflowExecutionAlreadyStarted{}, http.StatusConflict},
		{&serviceerror.InvalidArgument{}, http.StatusUnprocessableEntity},
		{&serviceerror.NamespaceNotFound{}, http.StatusUnprocessableEntity},
		{&serviceerror.PermissionDenied{}, http.StatusUnprocessableEntity},
		{&serviceerror.Unavailable{}, http.StatusServiceUnavailable},
		{context.DeadlineExceeded, http.StatusServiceUnavailable},
		{context.Canceled, http.StatusServiceUnavailable},
	} {
		if got := workflowStartErrorStatus(fmt.Errorf("start: %w", tc.err)); got != tc.want {
			t.Errorf("%T: got HTTP %d, want %d", tc.err, got, tc.want)
		}
	}
}
