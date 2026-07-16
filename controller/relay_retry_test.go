package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestShouldRetryTaskRelayNeverRetriesLocalUpstreamAmbiguity(t *testing.T) {
	t.Parallel()

	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	for _, status := range []int{http.StatusTooManyRequests, http.StatusTemporaryRedirect, http.StatusBadGateway} {
		taskErr := &dto.TaskError{StatusCode: status, LocalError: true}
		assert.False(t, shouldRetryTaskRelay(c, 1, taskErr, 3), "local status %d must not be retried", status)
	}
}
