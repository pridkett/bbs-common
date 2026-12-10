package terminal

// Notification is materialized by the sole terminal owner, just before display.
// An unmaterialized revoked/filtered notification returns empty text and is discarded.
// Producers must return bounded single-line text without blocking on I/O.
// Consumers must call Text on every received notification before waiting again.
// Hub notifications memoize that first materialization, so repeated calls cannot
// consume another event; already materialized text cannot be retroactively erased.
type Notification interface{ Text() string }

// TextNotification is a literal notification with no delivery-time policy.
// The console still removes terminal controls and never evaluates MCI codes.
type TextNotification string

func (n TextNotification) Text() string { return string(n) }
