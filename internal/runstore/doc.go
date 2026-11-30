// Package runstore stores worker checkpoints and run timelines in a workspace SQLite database.
// A Run has one owner. Separate runs can write through separate connections, and
// an OS file lock prevents two processes from continuing the same run.
package runstore
