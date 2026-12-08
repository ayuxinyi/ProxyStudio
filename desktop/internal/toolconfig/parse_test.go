package toolconfig

import (
	"reflect"
	"testing"
)

func TestGitOutputPreservesEmptyAndMultipleValues(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  []string
	}{
		{"", []string{""}},
		{"\x00", []string{""}},
		{"first\nline\x00second\x00", []string{"first\nline", "second"}},
		{"value\x00\x00", []string{"value", ""}},
	} {
		got := ParseGitOutput(tc.input)
		if !got.Exists || !reflect.DeepEqual(got.Items, tc.want) {
			t.Fatalf("unexpected Git value: %#v", got)
		}
	}
}

func TestNpmOutputPreservesRawStringsAndAbsence(t *testing.T) {
	values, err := ParseNpmOutput(`{"proxy":"http://${UNEXPANDED}:80","https-proxy":""}`)
	if err != nil || !reflect.DeepEqual(values["proxy"], Value{true, []string{"http://${UNEXPANDED}:80"}}) || !reflect.DeepEqual(values["https-proxy"], Value{true, []string{""}}) {
		t.Fatal(values, err)
	}
	for _, input := range []string{`null`, `{}`, `{"proxy":null}`} {
		values, err := ParseNpmOutput(input)
		if err != nil || !reflect.DeepEqual(values, map[string]Value{"proxy": {}, "https-proxy": {}}) {
			t.Fatal(values, err)
		}
	}
}

func TestNpmOutputRejectsUnsupportedShapes(t *testing.T) {
	for _, input := range []string{``, `[]`, `{"proxy":true}`, `{"proxy":[]}`, `{"other":1}`, `{"proxy":true,"proxy":"later"}`, `{} {}`} {
		if _, err := ParseNpmOutput(input); err == nil || err.Error() != "npm 用户代理配置不是受支持的字符串值" {
			t.Fatalf("unsupported npm output was accepted: %q", input)
		}
	}
}
