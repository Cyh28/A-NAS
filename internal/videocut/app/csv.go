package app

import (
	"bufio"
	"context"
	"encoding/csv"
	"fmt"
	"io"

	"github.com/zhongwater123/A-NAS/internal/videocut/db"
)

// The records VideoCut keeps for the product, exported as CSV by a command
// rather than a page (docs/specs/venus.md#埋点, PRD M8-7): `anas-api
// videocut-export <table>` writes one table to its standard output. The
// shape is #877's, which adds the page's events: the two branches unite
// CSVTables.

// CSVTable is one table the export writes.
type CSVTable struct {
	// Name is the command's argument.
	Name string
	// About is a line of the command's usage.
	About string
	// Write writes the table's header and rows from database.
	Write func(ctx context.Context, database *db.DB, out *csv.Writer) error
}

// CSVTables are the tables the export writes; each kind of record kept for
// the product adds one.
var CSVTables = []CSVTable{
	{Name: "assistant-messages", About: "the film page assistant's sentences and replies (#887)", Write: writeAssistantMessagesCSV},
	{Name: "assistant-ratings", About: "the 赞 and 踩 of the assistant's replies, by message_id (#887)", Write: writeAssistantRatingsCSV},
}

// WriteCSV writes table name of the database in root to out, reading it as
// the VideoCut service left it while the service runs (db.OpenReadOnly).
// The file begins with UTF-8's byte order mark, by which spreadsheets tell
// the members' Chinese apart from their own code page.
func WriteCSV(ctx context.Context, root, name string, out io.Writer) error {
	var table *CSVTable
	for i := range CSVTables {
		if CSVTables[i].Name == name {
			table = &CSVTables[i]
		}
	}
	if table == nil {
		return fmt.Errorf("no table %q to export", name)
	}
	database, err := db.OpenReadOnly(root)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	buffered := bufio.NewWriter(out)
	if _, err := buffered.WriteString("\xef\xbb\xbf"); err != nil {
		return err
	}
	writer := csv.NewWriter(buffered)
	if err := table.Write(ctx, database, writer); err != nil {
		return err
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return err
	}
	return buffered.Flush()
}
