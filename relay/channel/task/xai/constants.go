package xai

const ChannelName = "xai-video"

var ModelList = []string{
	"grok-imagine-video",
	"grok-imagine-video-1.5",
	"grok-imagine-video-1.5-preview",
	"grok-imagine-video-1.5-2026-05-30",
}

var validAspectRatios = map[string]struct{}{
	"1:1":  {},
	"16:9": {},
	"9:16": {},
	"4:3":  {},
	"3:4":  {},
	"3:2":  {},
	"2:3":  {},
}

var validResolutions = map[string]struct{}{
	"480p":  {},
	"720p":  {},
	"1080p": {},
}
