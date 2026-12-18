package loc

// Keep a sentinel's identity stable for errors.Is, even when the user
// changes the display language after the error was created.
type messageError struct{ message func() string }

func (e *messageError) Error() string { return e.message() }

func Error(message func() string) error { return &messageError{message} }
