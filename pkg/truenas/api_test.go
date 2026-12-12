package truenas

import (
	"encoding/json"
	"testing"
)

func TestTimestampFormats(t *testing.T) {
	tests := map[string]struct {
		input   string
		wantSec int64 // 0 means the zero time
		wantErr bool
	}{
		"truenas date": {`{"$date": 1765003600000}`, 1765003600, false},
		"rfc 3339":     {`"2025-12-06T07:26:40Z"`, 1765006000, false},
		"null":         {`null`, 0, false},
		"unparsable":   {`"yesterday"`, 0, true},
		"unsupported":  {`12`, 0, true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var got Timestamp
			err := json.Unmarshal([]byte(test.input), &got)
			if (err != nil) != test.wantErr {
				t.Fatalf("error = %v, want error %v", err, test.wantErr)
			}
			if test.wantErr {
				return
			}
			if test.wantSec == 0 && !got.IsZero() || test.wantSec != 0 && got.Unix() != test.wantSec {
				t.Errorf("got %v, want unix %d", got.Time, test.wantSec)
			}
		})
	}
}
