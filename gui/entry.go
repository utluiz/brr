package gui

// The app's entry in the right-click menu of the system's file manager:
// Finder, Files (Nautilus) and Explorer show it for a file or a folder,
// and it opens the app on that folder. The system shows it, not the app,
// so it is in the system's language, whatever language is chosen in the
// app. The bundle and the Linux package carry its words in every language
// of the app (tools/pack), and on Windows the app writes them when it adds
// the entry (cmd/brr-gui/explorer_windows.go).
var fileManagerEntry = Message{ID: "system.file_manager.entry", Text: "Rename with brr",
	About: "Entry of the right-click menu of the system's file manager (Finder, Files, Explorer), for a file or a folder; it opens the app on that folder, or on the folder that holds the file; brr is the app's name, kept as it is."}

// Entry returns the words of the app's entry in a file manager's menu, in
// a language of Languages.
func Entry(lang string) string { return In(lang, fileManagerEntry) }
