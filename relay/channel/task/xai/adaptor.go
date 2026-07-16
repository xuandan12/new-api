package xai

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel"
	taskcommon "github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/pkg/errors"
)

const (
	defaultDuration   = 6
	defaultResolution = "480p"
	defaultRatio      = "16:9"
	maxDuration       = 15
	maxReferences     = 7
	maxReferenceVideo = 10
)

type mediaInput struct {
	URL string `json:"url"`
}

type requestPayload struct {
	Model           string       `json:"model"`
	Prompt          string       `json:"prompt"`
	Duration        *int         `json:"duration,omitempty"`
	AspectRatio     *string      `json:"aspect_ratio,omitempty"`
	Resolution      *string      `json:"resolution,omitempty"`
	Image           *mediaInput  `json:"image,omitempty"`
	ReferenceImages []mediaInput `json:"reference_images,omitempty"`
}

type requestMetadata struct {
	Duration    *dto.IntValue `json:"duration,omitempty"`
	Seconds     *dto.IntValue `json:"seconds,omitempty"`
	AspectRatio string        `json:"aspect_ratio,omitempty"`
	Ratio       string        `json:"ratio,omitempty"`
	Resolution  string        `json:"resolution,omitempty"`
	Width       *int          `json:"width,omitempty"`
	Height      *int          `json:"height,omitempty"`
}

type createResponse struct {
	RequestID string         `json:"request_id"`
	Error     map[string]any `json:"error,omitempty"`
}

type taskResponse struct {
	Status   string         `json:"status"`
	Model    string         `json:"model,omitempty"`
	Progress int            `json:"progress,omitempty"`
	Video    *videoResult   `json:"video,omitempty"`
	Error    map[string]any `json:"error,omitempty"`
	Usage    map[string]any `json:"usage,omitempty"`
}

type videoResult struct {
	URL               string `json:"url,omitempty"`
	Duration          any    `json:"duration,omitempty"`
	RespectModeration *bool  `json:"respect_moderation,omitempty"`
}

type TaskAdaptor struct {
	taskcommon.BaseBilling
	apiKey  string
	baseURL string
}

var _ channel.TaskAdaptor = (*TaskAdaptor)(nil)
var _ channel.OpenAIVideoConverter = (*TaskAdaptor)(nil)

func IsVideoModel(modelName string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(modelName)), "grok-imagine-video")
}

func isVideo15Model(modelName string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(modelName)), "grok-imagine-video-1.5")
}

func (a *TaskAdaptor) Init(info *relaycommon.RelayInfo) {
	a.apiKey = info.ApiKey
	a.baseURL = info.ChannelBaseUrl
}

func (a *TaskAdaptor) ValidateRequestAndSetAction(c *gin.Context, info *relaycommon.RelayInfo) *dto.TaskError {
	if taskErr := relaycommon.ValidateBasicTaskRequest(c, info, constant.TaskActionGenerate); taskErr != nil {
		return taskErr
	}
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	modelName := info.UpstreamModelName
	if modelName == "" {
		modelName = req.Model
	}
	if modelName == "" {
		modelName = info.OriginModelName
	}
	if _, err := convertToRequestPayload(&req, modelName); err != nil {
		return service.TaskErrorWrapperLocal(err, "invalid_request", http.StatusBadRequest)
	}
	return nil
}

func (a *TaskAdaptor) BuildRequestURL(_ *relaycommon.RelayInfo) (string, error) {
	return buildXAIURL(a.baseURL, "/videos/generations")
}

func (a *TaskAdaptor) BuildRequestHeader(_ *gin.Context, req *http.Request, _ *relaycommon.RelayInfo) error {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.apiKey)
	return nil
}

func (a *TaskAdaptor) BuildRequestBody(c *gin.Context, info *relaycommon.RelayInfo) (io.Reader, error) {
	req, err := relaycommon.GetTaskRequest(c)
	if err != nil {
		return nil, err
	}
	modelName := info.UpstreamModelName
	if modelName == "" {
		modelName = req.Model
	}
	payload, err := convertToRequestPayload(&req, modelName)
	if err != nil {
		return nil, err
	}
	data, err := common.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(data), nil
}

func (a *TaskAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (*http.Response, error) {
	return channel.DoTaskApiRequest(a, c, info, requestBody)
}

func (a *TaskAdaptor) DoResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (taskID string, taskData []byte, taskErr *dto.TaskError) {
	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		taskErr = service.TaskErrorWrapper(err, "read_response_body_failed", http.StatusInternalServerError)
		return
	}
	_ = resp.Body.Close()

	var xResp createResponse
	if err := common.Unmarshal(responseBody, &xResp); err != nil {
		taskErr = service.TaskErrorWrapperLocal(errors.Wrapf(err, "body: %s", responseBody), "unmarshal_response_body_failed", http.StatusBadGateway)
		return
	}
	if strings.TrimSpace(xResp.RequestID) == "" {
		message := errorMessage(xResp.Error)
		if message == "" {
			message = "xAI response did not include request_id"
		}
		taskErr = service.TaskErrorWrapperLocal(fmt.Errorf("%s", message), "invalid_response", http.StatusBadGateway)
		return
	}

	video := dto.NewOpenAIVideo()
	video.ID = info.PublicTaskID
	video.TaskID = info.PublicTaskID
	video.CreatedAt = time.Now().Unix()
	video.Model = info.OriginModelName
	c.JSON(http.StatusOK, video)
	return xResp.RequestID, responseBody, nil
}

func (a *TaskAdaptor) FetchTask(baseURL, key string, body map[string]any, proxy string) (*http.Response, error) {
	taskID, ok := body["task_id"].(string)
	if !ok || strings.TrimSpace(taskID) == "" {
		return nil, fmt.Errorf("invalid task_id")
	}
	path := "/videos/" + url.PathEscape(taskID)
	uri, err := buildXAIURL(baseURL, path)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodGet, uri, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	client, err := service.GetHttpClientWithProxy(proxy)
	if err != nil {
		return nil, fmt.Errorf("new proxy http client failed: %w", err)
	}
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices {
		return resp, nil
	}

	responseBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, fmt.Errorf("read xAI polling error response failed: %w", readErr)
	}
	if resp.StatusCode == http.StatusRequestTimeout ||
		resp.StatusCode == http.StatusConflict ||
		resp.StatusCode == http.StatusTooEarly ||
		resp.StatusCode == http.StatusTooManyRequests ||
		resp.StatusCode >= http.StatusInternalServerError {
		return nil, fmt.Errorf("temporary xAI polling error: HTTP %d", resp.StatusCode)
	}

	var upstreamError struct {
		Error map[string]any `json:"error"`
	}
	_ = common.Unmarshal(responseBody, &upstreamError)
	message := errorMessage(upstreamError.Error)
	if message == "" {
		message = strings.TrimSpace(string(responseBody))
	}
	if message == "" {
		message = http.StatusText(resp.StatusCode)
	}
	if len(message) > 1000 {
		message = message[:1000]
	}
	failureBody, marshalErr := common.Marshal(taskResponse{
		Status: "failed",
		Error: map[string]any{
			"code":    fmt.Sprintf("http_%d", resp.StatusCode),
			"message": message,
		},
	})
	if marshalErr != nil {
		return nil, fmt.Errorf("marshal xAI polling failure failed: %w", marshalErr)
	}
	resp.Body = io.NopCloser(bytes.NewReader(failureBody))
	resp.ContentLength = int64(len(failureBody))
	return resp, nil
}

func (a *TaskAdaptor) GetModelList() []string {
	return ModelList
}

func (a *TaskAdaptor) GetChannelName() string {
	return ChannelName
}

func (a *TaskAdaptor) ParseTaskResult(respBody []byte) (*relaycommon.TaskInfo, error) {
	var xResp taskResponse
	if err := common.Unmarshal(respBody, &xResp); err != nil {
		return nil, errors.Wrap(err, "unmarshal xAI task result failed")
	}

	result := &relaycommon.TaskInfo{Code: 0}
	status := strings.ToLower(strings.TrimSpace(xResp.Status))
	switch status {
	case "pending":
		if xResp.Progress <= 0 {
			result.Status = model.TaskStatusQueued
			result.Progress = "20%"
		} else {
			result.Status = model.TaskStatusInProgress
			result.Progress = progressString(xResp.Progress, 30)
		}
	case "done":
		if xResp.Video == nil || strings.TrimSpace(xResp.Video.URL) == "" {
			result.Status = model.TaskStatusFailure
			result.Progress = "100%"
			result.Reason = "xAI task completed without video.url"
			break
		}
		if xResp.Video.RespectModeration != nil && !*xResp.Video.RespectModeration {
			result.Status = model.TaskStatusFailure
			result.Progress = "100%"
			result.Reason = "video was filtered by xAI content moderation"
			break
		}
		result.Status = model.TaskStatusSuccess
		result.Progress = "100%"
		result.Url = xResp.Video.URL
	case "failed", "expired":
		result.Status = model.TaskStatusFailure
		result.Progress = "100%"
		result.Reason = errorMessage(xResp.Error)
		if result.Reason == "" {
			if status == "expired" {
				result.Reason = "xAI video request expired"
			} else {
				result.Reason = "xAI video generation failed"
			}
		}
	case "":
		return nil, fmt.Errorf("xAI task response did not include status")
	default:
		return nil, fmt.Errorf("unknown xAI task status: %s", xResp.Status)
	}
	return result, nil
}

func (a *TaskAdaptor) ConvertToOpenAIVideo(originTask *model.Task) ([]byte, error) {
	var xResp taskResponse
	if len(originTask.Data) > 0 {
		_ = common.Unmarshal(originTask.Data, &xResp)
	}

	video := dto.NewOpenAIVideo()
	video.ID = originTask.TaskID
	video.TaskID = originTask.TaskID
	video.Model = originTask.Properties.OriginModelName
	video.Status = originTask.Status.ToVideoStatus()
	video.SetProgressStr(originTask.Progress)
	video.CreatedAt = originTask.CreatedAt
	if originTask.Status == model.TaskStatusSuccess || originTask.Status == model.TaskStatusFailure {
		video.CompletedAt = originTask.UpdatedAt
	}
	if xResp.Video != nil {
		if seconds := durationString(xResp.Video.Duration); seconds != "" {
			video.Seconds = seconds
		}
	}
	if resultURL := strings.TrimSpace(originTask.GetResultURL()); resultURL != "" {
		video.SetMetadata("url", resultURL)
	} else if xResp.Video != nil && strings.TrimSpace(xResp.Video.URL) != "" {
		video.SetMetadata("url", xResp.Video.URL)
	}
	if originTask.Status == model.TaskStatusFailure {
		message := strings.TrimSpace(originTask.FailReason)
		if message == "" {
			message = errorMessage(xResp.Error)
		}
		video.Error = &dto.OpenAIVideoError{Message: message, Code: errorCode(xResp.Error)}
	}
	return common.Marshal(video)
}

func convertToRequestPayload(req *relaycommon.TaskSubmitReq, modelName string) (*requestPayload, error) {
	modelName = strings.TrimSpace(modelName)
	if !IsVideoModel(modelName) {
		return nil, fmt.Errorf("unsupported xAI video model: %s", modelName)
	}

	var metadata requestMetadata
	if err := req.UnmarshalMetadata(&metadata); err != nil {
		return nil, errors.Wrap(err, "invalid metadata")
	}

	duration, err := requestDuration(req, metadata)
	if err != nil {
		return nil, err
	}
	ratioInput := firstNonEmpty(metadata.AspectRatio, metadata.Ratio, req.Size)
	width := intValue(metadata.Width)
	height := intValue(metadata.Height)
	hasExplicitRatio := strings.TrimSpace(ratioInput) != "" || (width > 0 && height > 0)
	ratio, err := normalizeAspectRatio(ratioInput, width, height)
	if err != nil {
		return nil, err
	}
	resolutionInput := firstNonEmpty(metadata.Resolution, resolutionFromDimensions(req.Size), resolutionFromWidthHeight(width, height))
	resolution, err := normalizeResolution(resolutionInput)
	if err != nil {
		return nil, err
	}

	references := cleanReferences(req.Images)
	if len(references) == 0 && strings.TrimSpace(req.Image) != "" {
		references = []string{strings.TrimSpace(req.Image)}
	}
	if len(references) > maxReferences {
		return nil, fmt.Errorf("xAI reference_images supports at most %d images", maxReferences)
	}
	if len(references) > 1 && duration > maxReferenceVideo {
		return nil, fmt.Errorf("xAI reference-to-video duration must be between 1 and %d seconds", maxReferenceVideo)
	}

	is15 := isVideo15Model(modelName)
	if is15 && len(references) != 1 {
		return nil, fmt.Errorf("%s requires exactly one image and does not support text-to-video or reference-to-video", modelName)
	}
	if resolution == "1080p" && (!is15 || len(references) != 1) {
		return nil, fmt.Errorf("1080p is only supported by grok-imagine-video-1.5 image-to-video")
	}

	payload := &requestPayload{
		Model:      modelName,
		Prompt:     strings.TrimSpace(req.Prompt),
		Duration:   &duration,
		Resolution: &resolution,
	}
	// xAI preserves the source image's aspect ratio for single-image i2v when
	// aspect_ratio is omitted. Text and multi-reference modes default to 16:9.
	if len(references) != 1 || hasExplicitRatio {
		payload.AspectRatio = &ratio
	}
	if len(references) == 1 {
		payload.Image = mediaFromString(references[0])
	} else if len(references) > 1 {
		payload.ReferenceImages = make([]mediaInput, 0, len(references))
		for _, reference := range references {
			payload.ReferenceImages = append(payload.ReferenceImages, *mediaFromString(reference))
		}
	}
	return payload, nil
}

func requestDuration(req *relaycommon.TaskSubmitReq, metadata requestMetadata) (int, error) {
	duration := req.Duration
	if strings.TrimSpace(req.Seconds) != "" {
		value, err := strconv.Atoi(strings.TrimSpace(req.Seconds))
		if err != nil {
			return 0, fmt.Errorf("invalid seconds: %s", req.Seconds)
		}
		duration = value
	}
	if duration == 0 && metadata.Duration != nil {
		duration = int(*metadata.Duration)
	}
	if duration == 0 && metadata.Seconds != nil {
		duration = int(*metadata.Seconds)
	}
	if duration == 0 {
		duration = defaultDuration
	}
	if duration < 1 || duration > maxDuration || duration > relaycommon.MaxTaskDurationSeconds {
		return 0, fmt.Errorf("xAI video duration must be between 1 and %d seconds", maxDuration)
	}
	return duration, nil
}

func normalizeAspectRatio(value string, width, height int) (string, error) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" && width > 0 && height > 0 {
		value = fmt.Sprintf("%dx%d", width, height)
	}
	if value == "" || value == "auto" || value == "adaptive" {
		return defaultRatio, nil
	}
	if _, ok := validAspectRatios[value]; ok {
		return value, nil
	}
	if parsedWidth, parsedHeight, ok := parseDimensions(value); ok {
		return closestAspectRatio(parsedWidth, parsedHeight), nil
	}
	return "", fmt.Errorf("unsupported xAI aspect_ratio: %s", value)
}

func normalizeResolution(value string) (string, error) {
	value = strings.TrimSpace(strings.ToLower(value))
	switch value {
	case "", "auto", "adaptive":
		return defaultResolution, nil
	case "480", "480p", "low":
		return "480p", nil
	case "720", "720p", "medium":
		return "720p", nil
	case "1080", "1080p", "high":
		return "1080p", nil
	default:
		if _, ok := validResolutions[value]; ok {
			return value, nil
		}
		return "", fmt.Errorf("unsupported xAI resolution: %s", value)
	}
}

func resolutionFromDimensions(value string) string {
	width, height, ok := parseDimensions(strings.TrimSpace(strings.ToLower(value)))
	if !ok {
		return ""
	}
	return resolutionFromWidthHeight(width, height)
}

func resolutionFromWidthHeight(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	shortSide := min(width, height)
	switch {
	case shortSide >= 1080:
		return "1080p"
	case shortSide >= 720:
		return "720p"
	default:
		return "480p"
	}
}

func parseDimensions(value string) (int, int, bool) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(value)), "x")
	if len(parts) != 2 {
		return 0, 0, false
	}
	width, errWidth := strconv.Atoi(strings.TrimSpace(parts[0]))
	height, errHeight := strconv.Atoi(strings.TrimSpace(parts[1]))
	return width, height, errWidth == nil && errHeight == nil && width > 0 && height > 0
}

func closestAspectRatio(width, height int) string {
	ratio := float64(width) / float64(height)
	best := defaultRatio
	bestDistance := math.MaxFloat64
	for candidate := range validAspectRatios {
		parts := strings.Split(candidate, ":")
		candidateWidth, _ := strconv.ParseFloat(parts[0], 64)
		candidateHeight, _ := strconv.ParseFloat(parts[1], 64)
		distance := math.Abs(ratio - candidateWidth/candidateHeight)
		if distance < bestDistance || (distance == bestDistance && candidate == defaultRatio) {
			best = candidate
			bestDistance = distance
		}
	}
	return best
}

func cleanReferences(values []string) []string {
	cleaned := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			cleaned = append(cleaned, value)
		}
	}
	return cleaned
}

func mediaFromString(value string) *mediaInput {
	return &mediaInput{URL: strings.TrimSpace(value)}
}

func buildXAIURL(baseURL, path string) (string, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		return "", fmt.Errorf("xAI base URL is empty")
	}
	if strings.HasSuffix(strings.ToLower(baseURL), "/v1") {
		baseURL = baseURL[:len(baseURL)-3]
	}
	return baseURL + "/v1/" + strings.TrimLeft(path, "/"), nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func intValue(value *int) int {
	if value == nil {
		return 0
	}
	return *value
}

func progressString(progress, fallback int) string {
	if progress <= 0 {
		progress = fallback
	}
	if progress >= 100 {
		progress = 99
	}
	return fmt.Sprintf("%d%%", progress)
}

func errorMessage(value map[string]any) string {
	if value == nil {
		return ""
	}
	message := strings.TrimSpace(fmt.Sprint(value["message"]))
	if message == "<nil>" {
		message = ""
	}
	code := errorCode(value)
	if code != "" && message != "" {
		return fmt.Sprintf("[%s] %s", code, message)
	}
	if message != "" {
		return message
	}
	if code != "" {
		return code
	}
	return ""
}

func errorCode(value map[string]any) string {
	if value == nil {
		return ""
	}
	code := strings.TrimSpace(fmt.Sprint(value["code"]))
	if code == "<nil>" {
		return ""
	}
	return code
}

func durationString(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		if v == math.Trunc(v) {
			return strconv.Itoa(int(v))
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int:
		return strconv.Itoa(v)
	default:
		return ""
	}
}
