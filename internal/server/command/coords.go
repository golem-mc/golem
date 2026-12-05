package command

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/nbt"
)

const (
	keyPosMixed          = "argument.pos.mixed"
	keyPosMissingDouble  = "argument.pos.missing.double"
	keyPosMissingInt     = "argument.pos.missing.int"
	keyPos3DIncomplete   = "argument.pos3d.incomplete"
	keyPos2DIncomplete   = "argument.pos2d.incomplete"
	keyRotIncomplete     = "argument.rotation.incomplete"
	keyPosUnloaded       = "argument.pos.unloaded"
	keyPosOutOfWorld     = "argument.pos.outofworld"
	keyPosOutOfBounds    = "argument.pos.outofbounds"
	keyDoubleExpected    = "parsing.double.expected"
	keyDoubleInvalid     = "parsing.double.invalid"
	keyFloatExpected     = "parsing.float.expected"
	keyFloatInvalid      = "parsing.float.invalid"
	keyIntExpected       = "parsing.int.expected"
	keyIntInvalid        = "parsing.int.invalid"
	keyExpectedSeparator = "command.expected.separator"
)

func loadedBlockPosRefusal(in Source, x, y, z int32) string {
	switch {
	case !in.BlockLoaded(x, y, z):
		return keyPosUnloaded
	case !in.InWorldBounds(x, y, z):
		return keyPosOutOfWorld
	}
	return ""
}

type coord struct {
	relative bool
	value    float64
}

func (c coord) resolve(current float64) float64 {
	if c.relative {
		return current + c.value
	}
	return c.value
}

type position struct {
	local   bool
	x, y, z coord
}

func (p position) at(src Source) (x, y, z float64) {
	pos := src.Position()
	if !p.local {
		return p.x.resolve(pos.X), p.y.resolve(pos.Y), p.z.resolve(pos.Z)
	}
	from := pos
	if src.AnchorEyes() {
		from = src.EyePosition()
	}
	dx, dy, dz := localOffset(pos.Yaw, pos.Pitch, p.x.value, p.y.value, p.z.value)
	return from.X + dx, from.Y + dy, from.Z + dz
}

func localOffset(yaw, pitch float32, left, up, forwards float64) (x, y, z float64) {
	const rad = float32(math.Pi) / 180
	yCos := world.MthCos(float64(float32(float32(yaw+90) * rad)))
	ySin := world.MthSin(float64(float32(float32(yaw+90) * rad)))
	xCos := world.MthCos(float64(float32(-pitch * rad)))
	xSin := world.MthSin(float64(float32(-pitch * rad)))
	xCosUp := world.MthCos(float64(float32(float32(-pitch+90) * rad)))
	xSinUp := world.MthSin(float64(float32(float32(-pitch+90) * rad)))
	fx, fy, fz := float64(float32(yCos*xCos)), float64(xSin), float64(float32(ySin*xCos))
	ux, uy, uz := float64(float32(yCos*xCosUp)), float64(xSinUp), float64(float32(ySin*xCosUp))
	lx := -(float64(fy*uz) - float64(fz*uy))
	ly := -(float64(fz*ux) - float64(fx*uz))
	lz := -(float64(fx*uy) - float64(fy*ux))
	x = float64(fx*forwards) + float64(ux*up) + float64(lx*left)
	y = float64(fy*forwards) + float64(uy*up) + float64(ly*left)
	z = float64(fz*forwards) + float64(uz*up) + float64(lz*left)
	return x, y, z
}

type coordReader struct {
	s   string
	cur int
}

func (r *coordReader) canRead() bool { return r.cur < len(r.s) }
func (r *coordReader) peek() byte    { return r.s[r.cur] }

func (r *coordReader) fail(key string, with ...string) *ParseError {
	return &ParseError{Key: key, With: with, Cursor: r.cur}
}

func (r *coordReader) readNumber() (start int, number string) {
	start = r.cur
	for r.canRead() && (r.peek() >= '0' && r.peek() <= '9' || r.peek() == '.' || r.peek() == '-') {
		r.cur++
	}
	return start, r.s[start:r.cur]
}

func (r *coordReader) readDouble() (float64, *ParseError) {
	return r.readReal(keyDoubleExpected, keyDoubleInvalid)
}

func (r *coordReader) readFloat() (float64, *ParseError) {
	return r.readReal(keyFloatExpected, keyFloatInvalid)
}

func (r *coordReader) readReal(expectedKey, invalidKey string) (float64, *ParseError) {
	start, number := r.readNumber()
	if number == "" {
		return 0, r.fail(expectedKey)
	}
	v, err := strconv.ParseFloat(number, 64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		r.cur = start
		return 0, r.fail(invalidKey, number)
	}
	return v, nil
}

func (r *coordReader) readInt() (int32, *ParseError) {
	start, number := r.readNumber()
	if number == "" {
		return 0, r.fail(keyIntExpected)
	}
	v, err := strconv.ParseInt(number, 10, 32)
	if err != nil {
		r.cur = start
		return 0, r.fail(keyIntInvalid, number)
	}
	return int32(v), nil
}

func (r *coordReader) hasValue() bool { return r.canRead() && r.peek() != ' ' }

func (r *coordReader) worldDouble(centre bool) (coord, *ParseError) {
	if r.canRead() && r.peek() == '^' {
		return coord{}, r.fail(keyPosMixed)
	}
	if !r.canRead() {
		return coord{}, r.fail(keyPosMissingDouble)
	}
	relative := r.peek() == '~'
	if relative {
		r.cur++
	}
	start := r.cur
	var v float64
	if r.hasValue() {
		var err *ParseError
		if v, err = r.readDouble(); err != nil {
			return coord{}, err
		}
	}
	if !relative && centre && !strings.Contains(r.s[start:r.cur], ".") {
		v += 0.5
	}
	return coord{relative: relative, value: v}, nil
}

func (r *coordReader) worldInt() (coord, *ParseError) {
	if r.canRead() && r.peek() == '^' {
		return coord{}, r.fail(keyPosMixed)
	}
	if !r.canRead() {
		return coord{}, r.fail(keyPosMissingInt)
	}
	relative := r.peek() == '~'
	if relative {
		r.cur++
	}
	if !r.hasValue() {
		return coord{relative: relative}, nil
	}
	if relative {
		v, err := r.readDouble()
		return coord{relative: true, value: v}, err
	}
	v, err := r.readInt()
	return coord{value: float64(v)}, err
}

func (r *coordReader) localDouble(start int) (coord, *ParseError) {
	if !r.canRead() {
		return coord{}, r.fail(keyPosMissingDouble)
	}
	if r.peek() != '^' {
		r.cur = start
		return coord{}, r.fail(keyPosMixed)
	}
	r.cur++
	if !r.hasValue() {
		return coord{}, nil
	}
	v, err := r.readDouble()
	return coord{value: v}, err
}

func (r *coordReader) components(n int, incomplete string, read func(i, start int) (coord, *ParseError)) ([]coord, *ParseError) {
	start := r.cur
	out := make([]coord, n)
	for i := range out {
		if i > 0 {
			if !r.canRead() || r.peek() != ' ' {
				r.cur = start
				return nil, r.fail(incomplete)
			}
			r.cur++
		}
		c, err := read(i, start)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func (r *coordReader) readPosition(block bool) (position, *ParseError) {
	return r.readPositionCentred(block, true)
}

func (r *coordReader) readPositionCentred(block, centre bool) (position, *ParseError) {
	local := r.canRead() && r.peek() == '^'
	cs, err := r.components(3, keyPos3DIncomplete, func(i, start int) (coord, *ParseError) {
		switch {
		case local:
			return r.localDouble(start)
		case block:
			return r.worldInt()
		default:
			return r.worldDouble(centre && i != 1)
		}
	})
	if err != nil {
		return position{}, err
	}
	return position{local: local, x: cs[0], y: cs[1], z: cs[2]}, nil
}

func (r *coordReader) readColumnPos() (x, z coord, err *ParseError) {
	if !r.canRead() {
		return coord{}, coord{}, r.fail(keyPos2DIncomplete)
	}
	cs, err := r.components(2, keyPos2DIncomplete, func(int, int) (coord, *ParseError) {
		return r.worldInt()
	})
	if err != nil {
		return coord{}, coord{}, err
	}
	return cs[0], cs[1], nil
}

func (r *coordReader) readRotation() (yaw, pitch coord, err *ParseError) {
	if !r.canRead() {
		return coord{}, coord{}, r.fail(keyRotIncomplete)
	}
	cs, err := r.components(2, keyRotIncomplete, func(int, int) (coord, *ParseError) {
		return r.worldDouble(false)
	})
	if err != nil {
		return coord{}, coord{}, err
	}
	return cs[0], cs[1], nil
}

func (r *coordReader) readVec2() (x, z coord, err *ParseError) {
	if !r.canRead() {
		return coord{}, coord{}, r.fail(keyPos2DIncomplete)
	}
	cs, err := r.components(2, keyPos2DIncomplete, func(int, int) (coord, *ParseError) {
		return r.worldDouble(true)
	})
	if err != nil {
		return coord{}, coord{}, err
	}
	return cs[0], cs[1], nil
}

func parseCoordinateArgument(parser int32, tokens []Token) *ParseError {
	span := joinSelector(tokens)
	r := &coordReader{s: span.text}
	var err *ParseError
	switch parser {
	case ParserRotation:
		_, _, err = r.readRotation()
	case ParserVec2:
		_, _, err = r.readVec2()
	case ParserColumnPos:
		_, _, err = r.readColumnPos()
	default:
		_, err = r.readPosition(parser == ParserBlockPos)
	}
	if err == nil && r.canRead() {
		err = r.fail(keyExpectedSeparator)
	}
	if err != nil {
		err.Cursor = span.absolute(err.Cursor)
	}
	return err
}

func parseIntegerArgument(tokens []Token, bounds *IntArg) *ParseError {
	span := joinSelector(tokens)
	r := &coordReader{s: span.text}
	v, err := r.readInt()
	if err != nil {
		err.Cursor = span.absolute(err.Cursor)
		return err
	}
	if bounds != nil {
		if bounds.HasMin && v < bounds.Min {
			return &ParseError{
				Key:    keyIntegerLow,
				With:   []string{strconv.Itoa(int(bounds.Min)), strconv.Itoa(int(v))},
				Cursor: span.absolute(0),
			}
		}
		if bounds.HasMax && v > bounds.Max {
			return &ParseError{
				Key:    keyIntegerBig,
				With:   []string{strconv.Itoa(int(bounds.Max)), strconv.Itoa(int(v))},
				Cursor: span.absolute(0),
			}
		}
	}
	if r.canRead() {
		return &ParseError{Key: keyExpectedSeparator, Cursor: span.absolute(r.cur)}
	}
	return nil
}

func parseFloatArgument(tokens []Token, bounds *FloatArg) *ParseError {
	span := joinSelector(tokens)
	r := &coordReader{s: span.text}
	v, err := r.readFloat()
	if err != nil {
		err.Cursor = span.absolute(err.Cursor)
		return err
	}
	f := float32(v)
	if bounds != nil {
		if bounds.HasMin && f < bounds.Min {
			return &ParseError{
				Key:    keyFloatLow,
				With:   []string{formatJavaFloat(bounds.Min), formatJavaFloat(f)},
				Cursor: span.absolute(0),
			}
		}
		if bounds.HasMax && f > bounds.Max {
			return &ParseError{
				Key:    keyFloatBig,
				With:   []string{formatJavaFloat(bounds.Max), formatJavaFloat(f)},
				Cursor: span.absolute(0),
			}
		}
	}
	if r.canRead() {
		return &ParseError{Key: keyExpectedSeparator, Cursor: span.absolute(r.cur)}
	}
	return nil
}

type positionCache struct {
	sync.Mutex
	byText map[string]position
}

const positionCacheMax = 1024

func (c *positionCache) read(words []string, parse func(*coordReader) (position, *ParseError)) (position, bool) {
	var buf [64]byte
	key := buf[:0]
	for i, w := range words {
		if i > 0 {
			key = append(key, ' ')
		}
		key = append(key, w...)
	}
	c.Lock()
	p, ok := c.byText[string(key)]
	c.Unlock()
	if ok {
		return p, true
	}
	text := string(key)
	p, err := parse(&coordReader{s: text})
	if err != nil {
		return p, false
	}
	c.Lock()
	if c.byText == nil || len(c.byText) >= positionCacheMax {
		c.byText = make(map[string]position, positionCacheMax)
	}
	c.byText[text] = p
	c.Unlock()
	return p, true
}

var vec3Cache, vec3ExactCache, blockPosCache positionCache

func parseVec3(words []string) (position, bool) {
	return vec3Cache.read(words, func(r *coordReader) (position, *ParseError) { return r.readPosition(false) })
}

func resolveVec3Exact(src Source, words []string) (x, y, z float64, ok bool) {
	p, ok := vec3ExactCache.read(words, func(r *coordReader) (position, *ParseError) { return r.readPositionCentred(false, false) })
	if !ok {
		return 0, 0, 0, false
	}
	x, y, z = p.at(src)
	return x, y, z, true
}

func parseBlockPos(words []string) (position, bool) {
	return blockPosCache.read(words, func(r *coordReader) (position, *ParseError) { return r.readPosition(true) })
}

func parseRotation(words []string) (yaw, pitch coord, ok bool) {
	r := &coordReader{s: strings.Join(words, " ")}
	yaw, pitch, err := r.readRotation()
	return yaw, pitch, err == nil
}

func resolveVec3(src Source, words []string) (x, y, z float64, ok bool) {
	p, ok := parseVec3(words)
	if !ok {
		return 0, 0, 0, false
	}
	x, y, z = p.at(src)
	return x, y, z, true
}

func resolveBlockPos(src Source, words []string) (x, y, z int32, ok bool) {
	p, ok := parseBlockPos(words)
	if !ok {
		return 0, 0, 0, false
	}
	x, y, z = p.block(src)
	return x, y, z, true
}

func (p position) block(src Source) (x, y, z int32) {
	fx, fy, fz := p.at(src)
	return rules.BlockOf(fx), rules.BlockOf(fy), rules.BlockOf(fz)
}

func resolveColumnPos(src Source, words []string) (x, z int32, ok bool) {
	r := &coordReader{s: strings.Join(words, " ")}
	cx, cz, err := r.readColumnPos()
	if err != nil {
		return 0, 0, false
	}
	at := src.Position()
	return rules.BlockOf(cx.resolve(at.X)), rules.BlockOf(cz.resolve(at.Z)), true
}

func isCoordish(word string) bool {
	if strings.HasPrefix(word, "~") || strings.HasPrefix(word, "^") {
		return true
	}
	r := &coordReader{s: word}
	_, err := r.readDouble()
	return err == nil && !r.canRead()
}

func formatCoord(v float64) string {
	return strconv.FormatFloat(v, 'f', 6, 64)
}

func formatJavaFloat(v float32) string { return formatJavaReal(float64(v), 32) }

func formatJavaDouble(v float64) string { return formatJavaReal(v, 64) }

func formatJavaReal(v float64, bits int) string { return nbt.JavaFloatText(v, bits) }

func parseInteger(word string) (int64, bool) {
	v, err := strconv.ParseInt(word, 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func formatInt(v int64) string {
	return strconv.FormatInt(v, 10)
}
