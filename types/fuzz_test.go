package types_test

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"testing"

	"github.com/discordgox/discordgox/types"
)

func FuzzAnyComponentUnmarshal(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"type":1,"components":[{"type":2,"style":1,"label":"Go","custom_id":"btn:go"}]}`),
		[]byte(`{"type":1,"components":[{"type":3,"custom_id":"sel:1","options":[{"label":"A","value":"a"}]}]}`),
		[]byte(`{"type":1,"components":[{"type":4,"custom_id":"inp:1","style":1,"label":"Name"}]}`),
		[]byte(`{"type":17,"accent_color":5793266,"components":[{"type":10,"content":"Hello Components v2"},{"type":9,"components":[{"type":10,"content":"Detail"}],"accessory":{"type":11,"media":{"url":"https://cdn.discordapp.com/embed/avatars/0.png"}}},{"type":14,"divider":true,"spacing":1}]}`),
		[]byte(`{"type":12,"items":[{"media":{"url":"https://example.com/a.png"},"description":"img","spoiler":false}]}`),
		[]byte(`{"type":13,"file":{"url":"attachment://report.txt"},"spoiler":true}`),
		[]byte(`{"type":18,"label":"Upload","description":"Desc","component":{"type":19,"custom_id":"file:1","min_values":1,"max_values":2}}`),
		[]byte(`{"type":999,"custom_field":"preserved","nested":[1,true,null]}`),
		[]byte(`null`),
		[]byte(`{}`),
		[]byte(`[]`),
		[]byte(`{invalid`),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		var cV2 types.AnyComponent
		if err := jsonv2.Unmarshal(data, &cV2); err == nil {
			_, _ = jsonv2.Marshal(cV2)
			_, _ = json.Marshal(cV2)
		}

		var cV1 types.AnyComponent
		if err := json.Unmarshal(data, &cV1); err == nil {
			_, _ = json.Marshal(cV1)
			_, _ = jsonv2.Marshal(cV1)
		}
	})
}

func FuzzAPIErrorUnmarshal(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"code":50013,"message":"Missing Permissions"}`),
		[]byte(`{"code":50035,"message":"Invalid Form Body","errors":{"components":{"0":{"components":{"0":{"custom_id":{"_errors":[{"code":"BASE_TYPE_REQUIRED","message":"This field is required"}]}}}}}}}`),
		[]byte(`{"code":10008,"message":"Unknown Message","errors":{"_errors":[{"code":"UNKNOWN","message":"bad"}]}}`),
		[]byte(`{"code":0,"message":"","errors":[1,2,"three",{"_errors":[{"code":"X","message":"Y"}]}]}`),
		[]byte(`{}`),
		[]byte(`{"errors":null}`),
		[]byte(`not-json`),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		var eV2 types.APIError
		_ = jsonv2.Unmarshal(data, &eV2)
		_ = eV2.Error()
		_ = eV2.FlattenErrors()

		var eV1 types.APIError
		_ = json.Unmarshal(data, &eV1)
		_ = eV1.Error()
		_ = eV1.FlattenErrors()
	})
}

func FuzzMessageDataUnmarshal(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"id":"123456789012345678","channel_id":"223456789012345678","content":"hi","timestamp":"2026-01-01T00:00:00Z","tts":false,"mention_everyone":false,"pinned":false,"type":0,"embeds":[{"title":"T","color":0}],"reactions":[{"count":1,"count_details":{"burst":0,"normal":1},"me":true,"me_burst":false,"emoji":{"id":null,"name":"👍"}}],"poll":{"question":{"text":"Q"},"answers":[{"answer_id":1,"poll_media":{"text":"A"}}],"allow_multiselect":false,"layout_type":1}}`),
		[]byte(`{"id":"1","channel_id":"2","components":[{"type":17,"components":[{"type":10,"content":"v2"}]}]}`),
		[]byte(`{}`),
		[]byte(`{broken`),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		var msg types.MessageData
		if err := jsonv2.Unmarshal(data, &msg); err == nil {
			_, _ = jsonv2.Marshal(msg)
		}
	})
}
