// Package logger writes human-readable text log files into a dated folder tree,
// one file per folder per day:
//
//	<Dir>/<folder>/<yyyy>/<mm>/<name>_<yyyy>-<mm>-<dd>.txt
//
// For example, with Dir set to C:\PIELogs and the folder "Roles":
//
//	C:\PIELogs\Roles\2026\12\roles_2026-12-08.txt
//
// Every line starts with its date and time, and info, warnings and errors all go
// into the same file. Related lines can be grouped into an Entry with a title
// (for example "NEW ROLE"); an entry is written in one piece, so entries from
// requests running at the same time never mix.
//
// Old files are never deleted unless Config.KeepDays is set.
//
// Basic use:
//
//	log, err := logger.New(logger.Config{Dir: `C:\PIELogs`})
//	if err != nil { ... }
//	defer log.Close()
//
//	roles, err := log.Folder("Roles")
//	if err != nil { ... }
//
//	e := roles.Entry("New role")
//	e.Field("By", "Ali Mahdi")
//	e.Info("Role created")
//	e.End()
package logger
