package xai

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildRequestURL(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		baseURL string
	}{
		{name: "plain", baseURL: "https://api.x.ai"},
		{name: "trailing slash", baseURL: "https://api.x.ai/"},
		{name: "versioned", baseURL: "https://api.x.ai/v1"},
		{name: "versioned trailing slash", baseURL: "https://api.x.ai/v1/"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			adaptor := &TaskAdaptor{}
			adaptor.Init(&relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: tt.baseURL}})
			requestURL, err := adaptor.BuildRequestURL(&relaycommon.RelayInfo{})
			require.NoError(t, err)
			assert.Equal(t, "https://api.x.ai/v1/videos/generations", requestURL)
		})
	}
}

func TestBuildRequestBodyUsesGenericNewAPIInputAndMappedModel(t *testing.T) {
	t.Parallel()

	req := relaycommon.TaskSubmitReq{
		Model:    "public-grok-alias",
		Prompt:   "Animate the first frame",
		Duration: 5,
		Images:   []string{"data:image/png;base64,abc"},
		Metadata: map[string]any{
			"aspect_ratio": "3:2",
			"resolution":   "1080p",
			"duration":     12,
			"model":        "must-not-override",
		},
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Set("task_request", req)

	adaptor := &TaskAdaptor{}
	body, err := adaptor.BuildRequestBody(c, &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "grok-imagine-video-1.5-preview"}})
	require.NoError(t, err)
	encoded, err := io.ReadAll(body)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(encoded), `"duration"`), "duration must be serialized exactly once")

	var payload map[string]any
	require.NoError(t, common.Unmarshal(encoded, &payload))
	assert.Equal(t, "grok-imagine-video-1.5-preview", payload["model"])
	assert.Equal(t, float64(5), payload["duration"], "top-level duration must take precedence over metadata")
	assert.Equal(t, "3:2", payload["aspect_ratio"])
	assert.Equal(t, "1080p", payload["resolution"])
	assert.Equal(t, map[string]any{"url": "data:image/png;base64,abc"}, payload["image"])
	assert.NotContains(t, payload, "reference_images")
}

func TestValidateRequestUsesMappedUpstreamModelForPublicAlias(t *testing.T) {
	t.Parallel()

	req := relaycommon.TaskSubmitReq{
		Model:    "public-video-alias",
		Prompt:   "Animate the image",
		Duration: 5,
		Images:   []string{"https://example.com/input.png"},
		Metadata: map[string]any{"resolution": "1080p"},
	}
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	encoded, err := common.Marshal(req)
	require.NoError(t, err)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", strings.NewReader(string(encoded)))
	c.Request.Header.Set("Content-Type", "application/json")

	info := &relaycommon.RelayInfo{
		OriginModelName: "public-video-alias",
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{},
		ChannelMeta: &relaycommon.ChannelMeta{
			UpstreamModelName: "grok-imagine-video-1.5-preview",
		},
	}
	taskErr := (&TaskAdaptor{}).ValidateRequestAndSetAction(c, info)
	require.Nil(t, taskErr)

	stored, err := relaycommon.GetTaskRequest(c)
	require.NoError(t, err)
	assert.Equal(t, "public-video-alias", stored.Model)
}

func TestConvertToRequestPayloadReferenceImages(t *testing.T) {
	t.Parallel()

	req := relaycommon.TaskSubmitReq{
		Prompt:   "Use both references",
		Duration: 10,
		Images:   []string{"https://example.com/a.png", "file_reference123"},
		Metadata: map[string]any{"aspect_ratio": "16:9", "resolution": "720p"},
	}
	payload, err := convertToRequestPayload(&req, "grok-imagine-video")
	require.NoError(t, err)
	assert.Nil(t, payload.Image)
	assert.Equal(t, []mediaInput{{URL: "https://example.com/a.png"}, {URL: "file_reference123"}}, payload.ReferenceImages)
}

func TestSingleImageOmitsImplicitAspectRatio(t *testing.T) {
	t.Parallel()

	req := relaycommon.TaskSubmitReq{
		Prompt:   "Animate the image without stretching",
		Duration: 5,
		Images:   []string{"https://example.com/input.png"},
	}
	payload, err := convertToRequestPayload(&req, "grok-imagine-video")
	require.NoError(t, err)
	assert.Nil(t, payload.AspectRatio)

	encoded, err := common.Marshal(payload)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), `"aspect_ratio"`)
}

func TestTextToVideoKeepsDefaultAspectRatio(t *testing.T) {
	t.Parallel()

	req := relaycommon.TaskSubmitReq{Prompt: "A sunrise", Duration: 5}
	payload, err := convertToRequestPayload(&req, "grok-imagine-video")
	require.NoError(t, err)
	require.NotNil(t, payload.AspectRatio)
	assert.Equal(t, "16:9", *payload.AspectRatio)
}

func TestConvertToRequestPayloadModelConstraints(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		modelName string
		req       relaycommon.TaskSubmitReq
		wantError string
	}{
		{
			name:      "1.5 requires an image",
			modelName: "grok-imagine-video-1.5-preview",
			req:       relaycommon.TaskSubmitReq{Prompt: "text only", Duration: 5},
			wantError: "requires exactly one image",
		},
		{
			name:      "1.5 rejects reference mode",
			modelName: "grok-imagine-video-1.5-preview",
			req: relaycommon.TaskSubmitReq{
				Prompt: "references", Duration: 5,
				Images: []string{"https://example.com/a.png", "https://example.com/b.png"},
			},
			wantError: "requires exactly one image",
		},
		{
			name:      "base model rejects 1080p",
			modelName: "grok-imagine-video",
			req: relaycommon.TaskSubmitReq{
				Prompt: "high resolution", Duration: 5,
				Metadata: map[string]any{"resolution": "1080p"},
			},
			wantError: "1080p is only supported",
		},
		{
			name:      "reference duration is capped",
			modelName: "grok-imagine-video",
			req: relaycommon.TaskSubmitReq{
				Prompt: "references", Duration: 11,
				Images: []string{"https://example.com/a.png", "https://example.com/b.png"},
			},
			wantError: "duration must be between 1 and 10",
		},
		{
			name:      "metadata duration cannot bypass provider cap",
			modelName: "grok-imagine-video",
			req: relaycommon.TaskSubmitReq{
				Prompt:   "unsafe duration",
				Metadata: map[string]any{"duration": relaycommon.MaxTaskDurationSeconds + 1},
			},
			wantError: "duration must be between 1 and 15",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := convertToRequestPayload(&tt.req, tt.modelName)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantError)
		})
	}
}

func TestDoResponseSeparatesPublicAndUpstreamTaskIDs(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	adaptor := &TaskAdaptor{}
	resp := &http.Response{Body: io.NopCloser(strings.NewReader(`{"request_id":"upstream-request-123"}`))}
	info := &relaycommon.RelayInfo{
		OriginModelName: "grok-imagine-video",
		TaskRelayInfo:   &relaycommon.TaskRelayInfo{PublicTaskID: "task_public123"},
	}

	upstreamID, taskData, taskErr := adaptor.DoResponse(c, resp, info)
	require.Nil(t, taskErr)
	assert.Equal(t, "upstream-request-123", upstreamID)
	assert.JSONEq(t, `{"request_id":"upstream-request-123"}`, string(taskData))
	assert.Contains(t, recorder.Body.String(), `"id":"task_public123"`)
	assert.Contains(t, recorder.Body.String(), `"task_id":"task_public123"`)
	assert.NotContains(t, recorder.Body.String(), "upstream-request-123")
}

func TestDoResponseRejectsMissingRequestIDWithoutRetry(t *testing.T) {
	t.Parallel()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	adaptor := &TaskAdaptor{}
	resp := &http.Response{Body: io.NopCloser(strings.NewReader(`{"status":"pending"}`))}

	_, _, taskErr := adaptor.DoResponse(c, resp, &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public123"}})
	require.NotNil(t, taskErr)
	assert.Equal(t, "invalid_response", taskErr.Code)
	assert.True(t, taskErr.LocalError, "an ambiguous successful submission must not be retried and double charged")
}

func TestParseTaskResult(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		body         string
		wantStatus   model.TaskStatus
		wantProgress string
		wantURL      string
		wantReason   string
		wantError    string
	}{
		{name: "queued", body: `{"status":"pending","progress":0}`, wantStatus: model.TaskStatusQueued, wantProgress: "20%"},
		{name: "processing", body: `{"status":"pending","progress":42}`, wantStatus: model.TaskStatusInProgress, wantProgress: "42%"},
		{name: "pending never uses terminal progress", body: `{"status":"pending","progress":100}`, wantStatus: model.TaskStatusInProgress, wantProgress: "99%"},
		{name: "done", body: `{"status":"done","progress":100,"video":{"url":"https://example.com/video.mp4","duration":5,"respect_moderation":true}}`, wantStatus: model.TaskStatusSuccess, wantProgress: "100%", wantURL: "https://example.com/video.mp4"},
		{name: "moderated", body: `{"status":"done","video":{"url":"https://example.com/video.mp4","respect_moderation":false}}`, wantStatus: model.TaskStatusFailure, wantProgress: "100%", wantReason: "filtered by xAI content moderation"},
		{name: "done without url", body: `{"status":"done","video":{}}`, wantStatus: model.TaskStatusFailure, wantProgress: "100%", wantReason: "without video.url"},
		{name: "failed", body: `{"status":"failed","error":{"code":"invalid_argument","message":"bad image"}}`, wantStatus: model.TaskStatusFailure, wantProgress: "100%", wantReason: "bad image"},
		{name: "expired", body: `{"status":"expired"}`, wantStatus: model.TaskStatusFailure, wantProgress: "100%", wantReason: "expired"},
		{name: "unknown", body: `{"status":"future_status"}`, wantError: "unknown xAI task status"},
	}

	adaptor := &TaskAdaptor{}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result, err := adaptor.ParseTaskResult([]byte(tt.body))
			if tt.wantError != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantStatus, model.TaskStatus(result.Status))
			assert.Equal(t, tt.wantProgress, result.Progress)
			assert.Equal(t, tt.wantURL, result.Url)
			if tt.wantReason != "" {
				assert.Contains(t, result.Reason, tt.wantReason)
			}
		})
	}
}

func TestFetchTaskTurnsPermanentHTTPErrorIntoTerminalFailure(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"invalid_api_key","message":"bad key"}}`))
	}))
	defer server.Close()

	resp, err := (&TaskAdaptor{}).FetchTask(server.URL, "test-key", map[string]any{"task_id": "request-123"}, "")
	require.NoError(t, err)
	require.NotNil(t, resp)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	result, err := (&TaskAdaptor{}).ParseTaskResult(body)
	require.NoError(t, err)
	assert.Equal(t, string(model.TaskStatusFailure), result.Status)
	assert.Contains(t, result.Reason, "bad key")
}

func TestFetchTaskKeepsRateLimitAsTransientPollingError(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"retry later"}}`))
	}))
	defer server.Close()

	resp, err := (&TaskAdaptor{}).FetchTask(server.URL, "test-key", map[string]any{"task_id": "request-123"}, "")
	require.Error(t, err)
	assert.Nil(t, resp)
	assert.Contains(t, err.Error(), "temporary xAI polling error")
}

func TestConvertToOpenAIVideoOmitsCompletedAtForActiveTask(t *testing.T) {
	t.Parallel()

	task := &model.Task{
		TaskID:    "task_public123",
		Status:    model.TaskStatusInProgress,
		Progress:  "42%",
		CreatedAt: 10,
		UpdatedAt: 20,
	}

	encoded, err := (&TaskAdaptor{}).ConvertToOpenAIVideo(task)
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), `"completed_at"`)
}

func TestConvertToOpenAIVideoUsesPublicTaskAndResultURL(t *testing.T) {
	t.Parallel()

	task := &model.Task{
		TaskID:    "task_public123",
		Status:    model.TaskStatusSuccess,
		Progress:  "100%",
		CreatedAt: 10,
		UpdatedAt: 20,
		Properties: model.Properties{
			OriginModelName: "grok-imagine-video",
		},
		PrivateData: model.TaskPrivateData{
			UpstreamTaskID: "upstream-secret",
			ResultURL:      "https://example.com/result.mp4",
		},
		Data: []byte(`{"status":"done","video":{"url":"https://example.com/result.mp4","duration":5}}`),
	}

	encoded, err := (&TaskAdaptor{}).ConvertToOpenAIVideo(task)
	require.NoError(t, err)
	var result dto.OpenAIVideo
	require.NoError(t, common.Unmarshal(encoded, &result))
	assert.Equal(t, "task_public123", result.ID)
	assert.Equal(t, "task_public123", result.TaskID)
	assert.Equal(t, dto.VideoStatusCompleted, result.Status)
	assert.Equal(t, "5", result.Seconds)
	assert.Equal(t, "https://example.com/result.mp4", result.Metadata["url"])
	assert.NotContains(t, string(encoded), "upstream-secret")
}
