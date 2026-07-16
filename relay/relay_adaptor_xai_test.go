package relay

import (
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetTaskAdaptorForXAIModel(t *testing.T) {
	t.Parallel()

	openAIPlatform := constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeOpenAI))
	adaptor, taskPlatform := GetTaskAdaptorForModel(openAIPlatform, "grok-imagine-video-1.5-preview")
	require.NotNil(t, adaptor)
	assert.Equal(t, constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeXai)), taskPlatform)
	assert.Equal(t, "xai-video", adaptor.GetChannelName())
	assert.Contains(t, adaptor.GetModelList(), "grok-imagine-video")
	assert.Contains(t, adaptor.GetModelList(), "grok-imagine-video-1.5-preview")
}

func TestGetTaskAdaptorForNonXAIModelKeepsPlatform(t *testing.T) {
	t.Parallel()

	platform := constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeOpenAI))
	adaptor, taskPlatform := GetTaskAdaptorForModel(platform, "sora-2")
	require.NotNil(t, adaptor)
	assert.Equal(t, platform, taskPlatform)
	assert.Equal(t, "sora", adaptor.GetChannelName())
}

func TestGetTaskAdaptorForEmptyModelKeepsDefaultPlatformAdaptor(t *testing.T) {
	t.Parallel()

	platform := constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeOpenAI))
	adaptor, taskPlatform := GetTaskAdaptorForModel(platform, "")
	require.NotNil(t, adaptor)
	assert.Equal(t, platform, taskPlatform)
	assert.Equal(t, "sora", adaptor.GetChannelName())
}
