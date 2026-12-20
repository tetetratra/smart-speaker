package sendtext

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestSendTextDeliversLiteralBody(t *testing.T) {
	for _, text := range []string{" 前半 **そのまま**。\n後半 https://example.invalid/ ", strings.Repeat("あ", maxChars)} {
		var got []string
		ctx := WithDelivery(context.Background(), func(s string, follow bool) {
			if follow {
				t.Fatal("省略した追い発話が有効")
			}
			got = append(got, s)
		})
		result, err := (Tool{}).Run(ctx, map[string]any{"text": text})
		if err != nil || !reflect.DeepEqual(result, map[string]any{"accepted": true}) {
			t.Fatalf("result = %v, error = %v", result, err)
		}
		if len(got) != 1 || got[0] != text {
			t.Fatal("音読の本文がそのまま1回渡りませんでした")
		}
	}
}

func TestSendTextRejectsInvalidOrNonConversationInput(t *testing.T) {
	ctx := WithDelivery(context.Background(), func(string, bool) { t.Error("音読を受け付けてはいけません") })
	for _, args := range []map[string]any{
		{},
		{"text": nil},
		{"text": "本文", "follow_up_on_silence": "true"},
		{"text": 123},
		{"text": " \n\t　"},
		{"text": strings.Repeat("あ", maxChars+1)},
		{"text": "本文", "url": "https://example.invalid/"},
	} {
		if out, err := (Tool{}).Run(ctx, args); err == nil || out != nil {
			t.Fatalf("不正な引数が通りました: %v, %v", out, err)
		}
	}
	if out, err := (Tool{}).Run(context.Background(), map[string]any{"text": "本文"}); err == nil || out != nil {
		t.Fatalf("会話外の呼び出しが通りました: %v, %v", out, err)
	}
}

func TestSendTextRequiresExplicitBooleanInModelSchema(t *testing.T) {
	def := (Tool{}).Definition()
	params := def["parameters"].(map[string]any)
	props := params["properties"].(map[string]any)
	if def["strict"] != true || params["additionalProperties"] != false || !reflect.DeepEqual(params["required"], []string{"text", "follow_up_on_silence"}) || props["follow_up_on_silence"].(map[string]any)["type"] != "boolean" {
		t.Fatal(def)
	}
}
