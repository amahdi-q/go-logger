package logger_test

import (
	"fmt"
	"os"
	"strings"
	"time"

	logger "github.com/amahdi-q/go-logger"
)

// The usual setup: one Logger for the whole application, one Writer per area.
func Example() {
	dir, _ := os.MkdirTemp("", "logs") // e.g. `C:\PIELogs` or "/var/log/myapp" in a real app
	defer os.RemoveAll(dir)

	log, err := logger.New(logger.Config{
		Dir: dir,
		// KeepDays: 0 is the default: files are never deleted
	})
	if err != nil {
		panic(err)
	}
	defer log.Close()

	roles, err := log.Folder("Roles") // <dir>/Roles/<yyyy>/<mm>/roles_<yyyy>-<mm>-<dd>.txt
	if err != nil {
		panic(err)
	}

	roles.Info("Roles service started")
	fmt.Println("ok")
	// Output: ok
}

// An Entry groups the lines of one action under a title and writes them together.
func ExampleWriter_Entry() {
	dir, _ := os.MkdirTemp("", "logs")
	defer os.RemoveAll(dir)

	log, _ := logger.New(logger.Config{Dir: dir})
	defer log.Close()
	roles, _ := log.Folder("Roles")

	e := roles.Entry("New role (request 9f2c4a1e)")
	defer e.End() // writes the title and all lines in one piece

	e.Field("By", "Ali Mahdi")
	e.Field("Role name", "Finance Viewer")
	e.Info("Role created, id 8")
}

// Keep files for 90 days; older files are removed in the background.
func ExampleConfig_keepDays() {
	dir, _ := os.MkdirTemp("", "logs")
	defer os.RemoveAll(dir)

	log, err := logger.New(logger.Config{
		Dir:      dir,
		KeepDays: 90,
	})
	if err != nil {
		panic(err)
	}
	defer log.Close() // stops the background cleanup
}

// Mask hides sensitive values written with Field.
func ExampleConfig_mask() {
	dir, _ := os.MkdirTemp("", "logs")
	defer os.RemoveAll(dir)

	log, _ := logger.New(logger.Config{
		Dir: dir,
		Mask: func(label, value string) string {
			if label == "CPR" && len(value) > 3 {
				return strings.Repeat("*", len(value)-3) + value[len(value)-3:]
			}
			return value
		},
	})
	defer log.Close()

	users, _ := log.Folder("Users")
	users.Field("CPR", "880112345") // written as "CPR: ******345"
}

// Use a fixed time zone for line times and the date folders.
func ExampleConfig_location() {
	dir, _ := os.MkdirTemp("", "logs")
	defer os.RemoveAll(dir)

	bahrain, err := time.LoadLocation("Asia/Bahrain") // on Windows, also: import _ "time/tzdata"
	if err != nil {
		panic(err)
	}
	log, _ := logger.New(logger.Config{Dir: dir, Location: bahrain})
	defer log.Close()
}
