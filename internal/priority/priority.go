// Package priority lifts the process back to normal scheduling priority when
// it was started below it.
//
// A Windows process inherits a below-normal priority class, low I/O priority
// and low page priority from whatever starts it (a background agent, or a Task
// Scheduler task at its default priority 7), and every engine it launches
// inherits them in turn. Windows then caps their disk reads: measured on one
// NVMe drive and file, about 10,000 random 4 KB reads/s at any queue depth,
// against about 580,000/s at normal priority. A model that reads a memory
// mapped table from disk during prompt processing slows down with it (Qwen4
// 35B prefill of new text: 559 and 1,509 t/s low, about 2,850 t/s normal).
//
// The server calls Raise before it starts any child, so the children need no
// handling of their own. On other platforms Raise does nothing: raising nice or
// ionice needs privileges.
package priority
