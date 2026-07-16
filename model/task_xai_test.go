package model

import (
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/stretchr/testify/assert"
)

func TestInitTaskStoresSelectedKeyForXAIPlatformOnOpenAIChannel(t *testing.T) {
	t.Parallel()

	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType: constant.ChannelTypeOpenAI,
			ApiKey:      "selected-multi-key",
		},
		TaskRelayInfo: &relaycommon.TaskRelayInfo{PublicTaskID: "task_public123"},
	}
	xaiPlatform := constant.TaskPlatform(strconv.Itoa(constant.ChannelTypeXai))
	task := InitTask(xaiPlatform, info)

	assert.Equal(t, xaiPlatform, task.Platform)
	assert.Equal(t, "selected-multi-key", task.PrivateData.Key)
}
