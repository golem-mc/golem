package command

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"testing"
)

func TestGoldenCommandTree(t *testing.T) {
	want := map[int]string{
		0: "07300d3675e6bd87209c282db7cabc83bae0067c06a32c4f0f80a19dd9f0be9d",
		1: "d12173dd9d8aaab00483c31f08bb9086d2d1f5f93b9af0fff518157f8e99c6fb",
		2: "cbc4af7daa228e4d359fda0fadc99ab07a6821b12c772c27f32a6fd571156d7b",
		3: "bfabda7737ba1882e8a4f3188df4a8fc8d2b5a8a906db8a84de03bd5d4380748",
		4: "9c7482679dd9c25d96a355f39dc30855d7aa88fc8510c9758e41206e01249e7f",
	}
	for level := 0; level <= 4; level++ {
		sum := sha256.Sum256(Encode(ForLevel(level)))
		got := hex.EncodeToString(sum[:])
		if w, ok := want[level]; ok && w != got {
			t.Errorf("level %d: %s != %s", level, got, w)
		} else if !ok {
			fmt.Printf("GOLDEN %d %s\n", level, got)
		}
	}
}
