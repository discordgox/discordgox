package snowflake_test

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"testing"

	"github.com/discordgox/discordgox/snowflake"
)

func FuzzSnowflakeParseAndJSON(f *testing.F) {
	f.Add([]byte(`"81384788765712384"`))
	f.Add([]byte(`"0"`))
	f.Add([]byte(`"18446744073709551615"`))
	f.Add([]byte(`"18446744073709551616"`))
	f.Add([]byte(`"-1"`))
	f.Add([]byte(`123456789012345678`))
	f.Add([]byte(`null`))
	f.Add([]byte(`""`))

	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = snowflake.Parse(string(data))

		var idV1 snowflake.ID
		if err := json.Unmarshal(data, &idV1); err == nil {
			_, _ = json.Marshal(idV1)
		}

		var idV2 snowflake.ID
		if err := jsonv2.Unmarshal(data, &idV2); err == nil {
			_, _ = jsonv2.Marshal(idV2)
		}
	})
}
