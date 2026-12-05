package command

import (
	"github.com/golem-mc/golem/internal/protocol"
)

func Encode(tree *Node) []byte {
	var nodes []*Node
	indices := map[*Node]int{}
	queue := []*Node{tree}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		if _, ok := indices[node]; ok {
			continue
		}
		indices[node] = len(nodes)
		nodes = append(nodes, node)
		for _, child := range node.Children {
			if _, ok := indices[child]; !ok {
				queue = append(queue, child)
			}
		}
		if node.Redirect != nil {
			if _, ok := indices[node.Redirect]; !ok {
				queue = append(queue, node.Redirect)
			}
		}
	}

	var b protocol.Buffer
	b.PutVarInt(int32(len(nodes)))
	for _, node := range nodes {
		var flags byte
		flags |= byte(node.Type)
		if node.Executable {
			flags |= flagExecutable
		}
		if node.Redirect != nil {
			flags |= flagHasRedirect
		}
		if node.Suggests != "" {
			flags |= flagHasSuggests
		}
		if node.Required > 0 {
			flags |= flagRestricted
		}
		b.PutU8(flags)
		b.PutVarInt(int32(len(node.Children)))
		for _, child := range node.Children {
			b.PutVarInt(int32(indices[child]))
		}
		if node.Redirect != nil {
			b.PutVarInt(int32(indices[node.Redirect]))
		}
		if node.Type != NodeRoot {
			b.PutString(node.Name)
		}
		if node.Type == NodeArgument {
			b.PutVarInt(node.Parser)
			if node.Parser == ParserInteger {
				var flags byte
				if node.Int != nil {
					if node.Int.HasMin {
						flags |= 0x01
					}
					if node.Int.HasMax {
						flags |= 0x02
					}
				}
				b.PutU8(flags)
				if flags&0x01 != 0 {
					b.PutI32(node.Int.Min)
				}
				if flags&0x02 != 0 {
					b.PutI32(node.Int.Max)
				}
			} else if node.Parser == ParserFloat && node.Float != nil {
				var flags byte
				if node.Float.HasMin {
					flags |= 0x01
				}
				if node.Float.HasMax {
					flags |= 0x02
				}
				b.PutU8(flags)
				if flags&0x01 != 0 {
					b.PutF32(node.Float.Min)
				}
				if flags&0x02 != 0 {
					b.PutF32(node.Float.Max)
				}
			} else if node.Properties != nil {
				node.Properties(&b)
			} else if node.Parser == ParserDouble {
				b.PutU8(0)
			} else if node.Parser == ParserEntity {
				var flags byte
				if node.EntityArg != nil {
					if node.EntityArg.Single {
						flags |= 0x01
					}
					if node.EntityArg.PlayersOnly {
						flags |= 0x02
					}
				}
				b.PutU8(flags)
			} else if (node.Parser == ParserResource || node.Parser == ParserResourceKey) && node.Resource != nil {
				b.PutString(node.Resource.Registry)
			}
		}
		if node.Suggests != "" {
			b.PutString(node.Suggests)
		}
	}
	b.PutVarInt(0)
	return b.Bytes()
}
