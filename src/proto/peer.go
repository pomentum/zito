package proto

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
)

// The codes of the peer messages the library reads and writes. A peer message has a four-byte code after its length.
const (
	CodeGetShareFileList      = 4
	CodeSharedFileList        = 5
	CodeUserInfoRequest       = 15
	CodeUserInfo              = 16
	CodeFolderContentsRequest = 36
	CodeFolderContents        = 37
	CodeTransferRequest       = 40
	CodeTransferResponse      = 41
	CodeQueueUpload           = 43
	CodePlaceInQueue          = 44
	CodeUploadFailed          = 46
	CodeUploadDenied          = 50
	CodePlaceInQueueRequest   = 51
)

// The limits on a list of shared files, which is much longer than an answer to a search.
const (
	// MaxListFiles is the most files read in a list of shared files or a folder's contents, all folders together.
	MaxListFiles = 500000
	// MaxPicture is the longest picture read in a user's info.
	MaxPicture = 4 << 20
	// maxListInflated is how large a compressed list may grow.
	maxListInflated = 64 << 20
)

// The directions of a transfer, as the protocol numbers them.
const (
	DirectionDownload = 0 // from a peer
	DirectionUpload   = 1 // to a peer
)

// Directory is a folder of shared files. In a list the files are named by their name in the folder, not by a path.
type Directory struct {
	Path  string
	Files []File
}

// SharedFileList is what a peer shares: its folders, and the folders it keeps private.
type SharedFileList struct {
	Public  []Directory
	Private []Directory
}

// ShareFileListRequest asks a peer for its list of shared files.
func ShareFileListRequest() []byte { return msg(CodeGetShareFileList, nil) }

func writeDirs(w *writer, dirs []Directory) error {
	w.u32(uint32(len(dirs)))
	for _, d := range dirs {
		w.str(d.Path)
		if err := writeFiles(w, d.Files); err != nil {
			return err
		}
	}
	return nil
}

func readDirs(r *reader, budget *int) ([]Directory, error) {
	n := r.count()
	var out []Directory
	for i := 0; i < n && r.err == nil; i++ {
		d := Directory{Path: r.str()}
		files, err := readFiles(r)
		if err != nil {
			return nil, err
		}
		if *budget -= len(files); *budget < 0 {
			return nil, ErrLarge
		}
		d.Files = files
		out = append(out, d)
	}
	return out, r.err
}

// compressed makes a message of a code whose body is compressed.
func compressed(code uint32, fill func(w *writer) error) ([]byte, error) {
	var body writer
	if err := fill(&body); err != nil {
		return nil, err
	}
	var out writer
	out.u32(code)
	zw := zlib.NewWriter(&out)
	if _, err := zw.Write(body.Bytes()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return Pack(out.Bytes()), nil
}

// inflated starts reading a message of a code whose body is compressed. The body is read as it grows, and is not allowed past a limit.
func inflated(payload []byte, code uint32) (*reader, func(), error) {
	if len(payload) < 4 {
		return nil, nil, ErrShort
	}
	if got := uint32(payload[0]) | uint32(payload[1])<<8 | uint32(payload[2])<<16 | uint32(payload[3])<<24; got != code {
		return nil, nil, codeError(code, got)
	}
	zr, err := zlib.NewReader(bytes.NewReader(payload[4:]))
	if err != nil {
		return nil, nil, fmt.Errorf("proto: the message is not compressed: %w", err)
	}
	return &reader{r: io.LimitReader(zr, maxListInflated)}, func() { zr.Close() }, nil
}

// Marshal makes the answer to ShareFileListRequest.
func (l SharedFileList) Marshal() ([]byte, error) {
	return compressed(CodeSharedFileList, func(w *writer) error {
		if err := writeDirs(w, l.Public); err != nil {
			return err
		}
		w.u32(0) // unknown, always 0
		return writeDirs(w, l.Private)
	})
}

// ParseSharedFileList reads the answer from a message without its length. The private folders are optional, as the protocol has them.
func ParseSharedFileList(payload []byte) (SharedFileList, error) {
	r, closeFn, err := inflated(payload, CodeSharedFileList)
	if err != nil {
		return SharedFileList{}, err
	}
	defer closeFn()
	budget := MaxListFiles
	var l SharedFileList
	if l.Public, err = readDirs(r, &budget); err != nil {
		return SharedFileList{}, err
	}
	if r.u32(); r.err == nil { // the unknown field, then the private folders
		if l.Private, err = readDirs(r, &budget); err != nil {
			return SharedFileList{}, err
		}
	} else {
		r.err = nil // a list that ends here has no private folders
	}
	return l, nil
}

// FolderContentsRequest asks a peer for the files of a folder, under a token of the caller's.
func FolderContentsRequest(token uint32, folder string) []byte {
	return msg(CodeFolderContentsRequest, func(w *writer) { w.u32(token); w.str(folder) })
}

// ParseFolderContentsRequest reads the request from a message without its length.
func ParseFolderContentsRequest(payload []byte) (token uint32, folder string, err error) {
	r, err := head(payload, CodeFolderContentsRequest)
	if err != nil {
		return 0, "", err
	}
	token, folder = r.u32(), r.str()
	return token, folder, r.err
}

// FolderContents is the answer to FolderContentsRequest: the folder and the folders under it that the peer lists.
type FolderContents struct {
	Token   uint32
	Folder  string
	Folders []Directory
}

// Marshal makes the answer.
func (f FolderContents) Marshal() ([]byte, error) {
	return compressed(CodeFolderContents, func(w *writer) error {
		w.u32(f.Token)
		w.str(f.Folder)
		return writeDirs(w, f.Folders)
	})
}

// ParseFolderContents reads the answer from a message without its length.
func ParseFolderContents(payload []byte) (FolderContents, error) {
	r, closeFn, err := inflated(payload, CodeFolderContents)
	if err != nil {
		return FolderContents{}, err
	}
	defer closeFn()
	f := FolderContents{Token: r.u32(), Folder: r.str()}
	budget := MaxListFiles
	if f.Folders, err = readDirs(r, &budget); err != nil {
		return FolderContents{}, err
	}
	if r.err != nil {
		return FolderContents{}, r.err
	}
	return f, nil
}

// Permission says who may upload to a user, as a user's info states it.
const (
	PermissionNoOne     = 0
	PermissionEveryone  = 1
	PermissionUsersList = 2
	PermissionPermitted = 3
)

// UserInfo is what a user says of themselves to a peer that asks.
type UserInfo struct {
	Description string
	Picture     []byte
	UploadSlots uint32
	QueueSize   uint32
	SlotFree    bool
	Permission  uint32
}

// UserInfoRequest asks a peer for its info.
func UserInfoRequest() []byte { return msg(CodeUserInfoRequest, nil) }

// Marshal makes the answer to UserInfoRequest.
func (u UserInfo) Marshal() ([]byte, error) {
	if len(u.Picture) > MaxPicture || len(u.Description) > MaxString {
		return nil, ErrLarge
	}
	return msg(CodeUserInfo, func(w *writer) {
		w.str(u.Description)
		w.bool(len(u.Picture) > 0)
		if len(u.Picture) > 0 {
			w.u32(uint32(len(u.Picture)))
			w.Write(u.Picture)
		}
		w.u32(u.UploadSlots)
		w.u32(u.QueueSize)
		w.bool(u.SlotFree)
		w.u32(u.Permission)
	}), nil
}

// ParseUserInfo reads the answer from a message without its length. The permission is optional, as the protocol has it.
func ParseUserInfo(payload []byte) (UserInfo, error) {
	r, err := head(payload, CodeUserInfo)
	if err != nil {
		return UserInfo{}, err
	}
	u := UserInfo{Description: r.str()}
	if r.bool() {
		n := r.u32()
		if r.err == nil && n > MaxPicture {
			return UserInfo{}, ErrLarge
		}
		if r.err == nil {
			var pic bytes.Buffer
			if _, err := io.CopyN(&pic, r.r, int64(n)); err != nil {
				return UserInfo{}, ErrShort
			}
			u.Picture = pic.Bytes()
		}
	}
	u.UploadSlots, u.QueueSize, u.SlotFree = r.u32(), r.u32(), r.bool()
	if r.err != nil {
		return UserInfo{}, r.err
	}
	if r.left() >= 4 {
		u.Permission = r.u32()
	}
	return u, nil
}

// TransferRequest is the message that opens a transfer. The uploader sends it with DirectionUpload and the size of the file.
type TransferRequest struct {
	Direction uint32
	Token     uint32
	Path      string
	Size      uint64 // only for DirectionUpload
}

// Marshal makes the message.
func (t TransferRequest) Marshal() []byte {
	return msg(CodeTransferRequest, func(w *writer) {
		w.u32(t.Direction)
		w.u32(t.Token)
		w.str(t.Path)
		if t.Direction == DirectionUpload {
			w.u64(t.Size)
		}
	})
}

// ParseTransferRequest reads it from a message without its length.
func ParseTransferRequest(payload []byte) (TransferRequest, error) {
	r, err := head(payload, CodeTransferRequest)
	if err != nil {
		return TransferRequest{}, err
	}
	t := TransferRequest{Direction: r.u32(), Token: r.u32(), Path: r.str()}
	if t.Direction == DirectionUpload {
		t.Size = r.u64()
	}
	if r.err != nil {
		return TransferRequest{}, r.err
	}
	return t, nil
}

// TransferResponse is the answer to a TransferRequest. When Allowed is false, Reason says why. A peer that answers a request to download
// from it adds the file's size.
type TransferResponse struct {
	Token   uint32
	Allowed bool
	Reason  string
	Size    uint64
}

// TransferReply makes an answer: allowed, or refused with a reason.
func TransferReply(token uint32, allowed bool, reason string) []byte {
	return msg(CodeTransferResponse, func(w *writer) {
		w.u32(token)
		w.bool(allowed)
		if !allowed {
			w.str(reason)
		}
	})
}

// ParseTransferResponse reads it from a message without its length.
func ParseTransferResponse(payload []byte) (TransferResponse, error) {
	r, err := head(payload, CodeTransferResponse)
	if err != nil {
		return TransferResponse{}, err
	}
	t := TransferResponse{Token: r.u32(), Allowed: r.bool()}
	switch {
	case r.err != nil:
	case t.Allowed && r.left() >= 8:
		t.Size = r.u64()
	case !t.Allowed:
		t.Reason = r.str()
	}
	if r.err != nil {
		return TransferResponse{}, r.err
	}
	return t, nil
}

// The reasons the protocol gives for a refusal.
const (
	ReasonNotShared = "File not shared."
	ReasonQueued    = "Queued"
	ReasonCancelled = "Cancelled"
	ReasonComplete  = "Complete"
	ReasonReadError = "File read error."
	ReasonTooMany   = "Too many files"
	ReasonShutdown  = "Pending shutdown."
)

// QueueUpload asks a peer to upload a file to this client, when it has a slot.
func QueueUpload(path string) []byte { return oneStr(CodeQueueUpload, path) }

// PlaceInQueueRequest asks where a file is in a peer's queue.
func PlaceInQueueRequest(path string) []byte { return oneStr(CodePlaceInQueueRequest, path) }

// UploadFailed tells a peer that an upload to it failed.
func UploadFailed(path string) []byte { return oneStr(CodeUploadFailed, path) }

// PlaceInQueueResponse says where a file is in this client's queue.
func PlaceInQueueResponse(path string, place uint32) []byte {
	return msg(CodePlaceInQueue, func(w *writer) { w.str(path); w.u32(place) })
}

// UploadDenied tells a peer its request to upload a file is refused, with a reason.
func UploadDenied(path, reason string) []byte {
	return msg(CodeUploadDenied, func(w *writer) { w.str(path); w.str(reason) })
}

// ParseQueueUpload, ParsePlaceInQueueRequest and ParseUploadFailed read a message that holds one file path.
func ParseQueueUpload(payload []byte) (string, error) { return parseStr(payload, CodeQueueUpload) }

// ParsePlaceInQueueRequest reads the path of the file a peer asks the place of.
func ParsePlaceInQueueRequest(payload []byte) (string, error) {
	return parseStr(payload, CodePlaceInQueueRequest)
}

// ParseUploadFailed reads the path of the file whose upload failed.
func ParseUploadFailed(payload []byte) (string, error) { return parseStr(payload, CodeUploadFailed) }

// QueuePlace is where a file is in a peer's queue.
type QueuePlace struct {
	Path  string
	Place uint32
}

// ParsePlaceInQueueResponse reads it from a message without its length.
func ParsePlaceInQueueResponse(payload []byte) (QueuePlace, error) {
	r, err := head(payload, CodePlaceInQueue)
	if err != nil {
		return QueuePlace{}, err
	}
	q := QueuePlace{Path: r.str(), Place: r.u32()}
	if r.err != nil {
		return QueuePlace{}, r.err
	}
	return q, nil
}

// Denied is a request to upload that a peer refused.
type Denied struct {
	Path   string
	Reason string
}

// ParseUploadDenied reads it from a message without its length.
func ParseUploadDenied(payload []byte) (Denied, error) {
	r, err := head(payload, CodeUploadDenied)
	if err != nil {
		return Denied{}, err
	}
	d := Denied{Path: r.str(), Reason: r.str()}
	if r.err != nil {
		return Denied{}, r.err
	}
	return d, nil
}

// FileTicket is what the uploader writes first on a file connection, after the first message between peers: the transfer's token as four
// bytes with no length. FileOffset is what the downloader writes back: how many bytes of the file it already has, as eight bytes.
func FileTicket(token uint32) []byte {
	var w writer
	w.u32(token)
	return w.Bytes()
}

// FileOffset makes the offset the downloader sends.
func FileOffset(offset uint64) []byte {
	var w writer
	w.u64(offset)
	return w.Bytes()
}

// ParseFileTicket and ParseFileOffset read the four and the eight bytes.
func ParseFileTicket(b []byte) (uint32, error) {
	if len(b) < 4 {
		return 0, ErrShort
	}
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24, nil
}

// ParseFileOffset reads the 8 bytes a downloader sends on a file connection: where in the file it wants the bytes to start.
func ParseFileOffset(b []byte) (uint64, error) {
	if len(b) < 8 {
		return 0, ErrShort
	}
	var v uint64
	for i := 7; i >= 0; i-- {
		v = v<<8 | uint64(b[i])
	}
	return v, nil
}
