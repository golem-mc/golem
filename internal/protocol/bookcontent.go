package protocol

import "slices"

type FilterablePage struct {
	Raw      string
	Filtered *string
}

type WritableBook struct {
	Pages []FilterablePage
}

type WrittenPage struct {
	Raw      Text
	Filtered *Text
}

type WrittenBook struct {
	Title         string
	FilteredTitle *string
	Author        string
	Generation    int32
	Pages         []WrittenPage
	Resolved      bool
}

func stringFits(s string, maxUnits int) bool {
	return utf16Len(utf8Replaced(s)) <= maxUnits
}

func (s *ItemStack) SetWritableBook(book WritableBook) bool {
	if len(book.Pages) > 100 {
		return false
	}
	var value Buffer
	value.PutVarInt(int32(len(book.Pages)))
	for _, page := range book.Pages {
		if !stringFits(page.Raw, 1024) || (page.Filtered != nil && !stringFits(*page.Filtered, 1024)) {
			return false
		}
		value.PutString(page.Raw)
		value.PutBool(page.Filtered != nil)
		if page.Filtered != nil {
			value.PutString(*page.Filtered)
		}
	}
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentWritableBookContent, Data: value.Bytes()})
	return true
}

func (s *ItemStack) RemoveWritableBook() { s.dropRaw(DataComponentWritableBookContent) }

func (s ItemStack) WritableBookOf() (WritableBook, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentWritableBookContent {
			continue
		}
		r := NewReader(raw.Data)
		book, ok := writableBookValue(r)
		if !ok || r.Remaining() != 0 {
			return WritableBook{}, false
		}
		return book, true
	}
	return WritableBook{}, false
}

func writableBookValue(r *Reader) (WritableBook, bool) {
	pages := r.ReadVarInt()
	if r.Err() != nil || pages < 0 || pages > 100 {
		return WritableBook{}, false
	}
	book := WritableBook{Pages: make([]FilterablePage, 0, pages)}
	for range pages {
		page := FilterablePage{Raw: r.ReadString(1024)}
		if r.ReadBool() {
			filtered := r.ReadString(1024)
			page.Filtered = &filtered
		}
		book.Pages = append(book.Pages, page)
	}
	if r.Err() != nil {
		return WritableBook{}, false
	}
	return book, true
}

func (s *ItemStack) SetWrittenBook(book WrittenBook) bool {
	if !stringFits(book.Title, 32) ||
		(book.FilteredTitle != nil && !stringFits(*book.FilteredTitle, 32)) ||
		!stringFits(book.Author, 32767) ||
		book.Generation < 0 || book.Generation > 3 {
		return false
	}
	var value Buffer
	value.PutString(book.Title)
	value.PutBool(book.FilteredTitle != nil)
	if book.FilteredTitle != nil {
		value.PutString(*book.FilteredTitle)
	}
	value.PutString(book.Author)
	value.PutVarInt(book.Generation)
	value.PutVarInt(int32(len(book.Pages)))
	for _, page := range book.Pages {
		value.PutText(page.Raw)
		value.PutBool(page.Filtered != nil)
		if page.Filtered != nil {
			value.PutText(*page.Filtered)
		}
	}
	value.PutBool(book.Resolved)
	s.Raw = slices.Clone(s.Raw)
	s.putRaw(RawComponent{Type: DataComponentWrittenBookContent, Data: value.Bytes()})
	return true
}

func (s ItemStack) WrittenBookOf() (WrittenBook, bool) {
	for _, raw := range s.Raw {
		if raw.Type != DataComponentWrittenBookContent {
			continue
		}
		r := NewReader(raw.Data)
		book, ok := writtenBookValue(r, ReadComponentText)
		if !ok || r.Remaining() != 0 {
			return WrittenBook{}, false
		}
		return book, true
	}
	return WrittenBook{}, false
}

func writtenBookValue(r *Reader, readPage func(*Reader) (Text, bool)) (WrittenBook, bool) {
	var book WrittenBook
	book.Title = r.ReadString(32)
	if r.ReadBool() {
		filtered := r.ReadString(32)
		book.FilteredTitle = &filtered
	}
	book.Author = r.ReadString(32767)
	book.Generation = r.ReadVarInt()
	pages := r.ReadVarInt()
	if r.Err() != nil || pages < 0 || book.Generation < 0 || book.Generation > 3 {
		return WrittenBook{}, false
	}
	for range pages {
		raw, ok := readPage(r)
		if !ok {
			return WrittenBook{}, false
		}
		page := WrittenPage{Raw: raw}
		if r.ReadBool() {
			filtered, ok := readPage(r)
			if !ok {
				return WrittenBook{}, false
			}
			page.Filtered = &filtered
		}
		book.Pages = append(book.Pages, page)
	}
	book.Resolved = r.ReadBool()
	if r.Err() != nil {
		return WrittenBook{}, false
	}
	return book, true
}
