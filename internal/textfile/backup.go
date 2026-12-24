package textfile

// Fingerprint identifies the last disk revision, including its original
// encoding and line endings. As with SameContent, exclude concurrent saves.
func (f *File) Fingerprint() [32]byte { return f.digest() }

// FromBackup keeps the revision seen before the editor closed. The next
// SaveAs must still detect a change made while the editor wasn't running.
func FromBackup(path string, enc Encoding, sum [32]byte) *File {
	f := &File{path: path, sum: sum}
	f.enc.Store(&enc)
	return f
}
