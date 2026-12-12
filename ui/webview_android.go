package ui

import "github.com/goi-gui/goi/internal/platform"

// TakeWebviewCommand returns the next command for the activity's native web
// view, or "". The generated Android entry hands it to Java.
func TakeWebviewCommand() string { return platform.TakeWebviewCommand() }

// QueueWebviewMessage delivers a message a page posted through its bridge. The
// generated Android entry calls it from Java.
func QueueWebviewMessage(id int, msg string) { platform.QueueWebviewMessage(id, msg) }
