package domain

// BookID identifies a book.
type BookID string

// Book is a single physical copy; it is either on the shelf or on loan.
type Book struct {
	id     BookID
	title  string
	author string
	onLoan bool
}

// NewBook adds a copy to the catalogue.
func NewBook(id BookID, title, author string) (*Book, error) {
	title, err := requireText("title", title)
	if err != nil {
		return nil, err
	}
	author, err = requireText("author", author)
	if err != nil {
		return nil, err
	}
	return &Book{id: id, title: title, author: author}, nil
}

// RestoreBook rebuilds a book from storage.
func RestoreBook(id BookID, title, author string, onLoan bool) *Book {
	return &Book{id: id, title: title, author: author, onLoan: onLoan}
}

// ID returns the book's identity.
func (b *Book) ID() BookID { return b.id }

// Title returns the title.
func (b *Book) Title() string { return b.title }

// Author returns the author.
func (b *Book) Author() string { return b.author }

// Available reports whether the book is on the shelf.
func (b *Book) Available() bool { return !b.onLoan }
