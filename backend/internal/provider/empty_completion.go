package provider

// EmptyCompletion means a recognized generation stream ended with no answer.
// An optional usage frame belongs to accounting even though nothing was sent.
type EmptyCompletion struct {
	UsageFrame []byte
}

func (*EmptyCompletion) Error() string { return "上游已结束本轮回复，但没有返回内容" }

func (e *EmptyCompletion) UndeliveredFrames() [][]byte {
	if len(e.UsageFrame) == 0 {
		return nil
	}
	return [][]byte{e.UsageFrame}
}
