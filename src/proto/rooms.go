package proto

// The codes of the server messages about rooms.
const (
	CodeSayChatroom             = 13
	CodeJoinRoom                = 14
	CodeLeaveRoom               = 15
	CodeUserJoinedRoom          = 16
	CodeUserLeftRoom            = 17
	CodeRoomList                = 64
	CodeRoomTickers             = 113
	CodeRoomTickerAdded         = 114
	CodeRoomTickerRemoved       = 115
	CodeSetRoomTicker           = 116
	CodeRoomMembers             = 133
	CodeAddRoomMember           = 134
	CodeRemoveRoomMember        = 135
	CodeCancelRoomMembership    = 136
	CodeCancelRoomOwnership     = 137
	CodeRoomMembershipGranted   = 139
	CodeRoomMembershipRevoked   = 140
	CodeEnableRoomInvitations   = 141
	CodeAddRoomOperator         = 143
	CodeRemoveRoomOperator      = 144
	CodeRoomOperatorshipGranted = 145
	CodeRoomOperatorshipRevoked = 146
	CodeRoomOperators           = 148
	CodeJoinGlobalRoom          = 150
	CodeLeaveGlobalRoom         = 151
	CodeGlobalRoomMessage       = 152
	CodeCantCreateRoom          = 1003
)

// RoomUser is a user of a room, with what the server says of them.
type RoomUser struct {
	Username string
	Status   uint32
	AvgSpeed uint32
	Files    uint32
	Folders  uint32
}

// RoomState is what the server says when this client joins a room. Owner and Operators are set for a private room.
type RoomState struct {
	Room      string
	Users     []RoomUser
	Private   bool
	Owner     string
	Operators []string
}

// JoinRoom joins a room, and makes it, as a private one when private is set, if it does not exist.
func JoinRoom(room string, private bool) []byte {
	return msg(CodeJoinRoom, func(w *writer) {
		w.str(room)
		if private {
			w.u32(1)
		} else {
			w.u32(0)
		}
	})
}

// ParseJoinRoom reads the answer to JoinRoom from a message without its length.
func ParseJoinRoom(payload []byte) (RoomState, error) {
	r, err := head(payload, CodeJoinRoom)
	if err != nil {
		return RoomState{}, err
	}
	st := RoomState{Room: r.str()}
	names := r.strs()
	statuses := r.u32s()
	nstats := r.count()
	type stat struct{ speed, files, folders uint32 }
	var stats []stat
	for i := 0; i < nstats && r.err == nil; i++ {
		s := stat{speed: r.u32()}
		r.u32() // the number of uploads, which the protocol no longer uses
		r.u32() // unknown, always 0
		s.files, s.folders = r.u32(), r.u32()
		stats = append(stats, s)
	}
	r.u32s() // whether each user has all their slots in use, which the protocol no longer uses
	r.strs() // country codes, which are deprecated
	if r.err != nil {
		return RoomState{}, r.err
	}
	for i, n := range names {
		u := RoomUser{Username: n}
		if i < len(statuses) {
			u.Status = statuses[i]
		}
		if i < len(stats) {
			u.AvgSpeed, u.Files, u.Folders = stats[i].speed, stats[i].files, stats[i].folders
		}
		st.Users = append(st.Users, u)
	}
	if r.left() > 0 { // a private room carries its owner and its operators
		st.Private = true
		st.Owner = r.str()
		st.Operators = r.strs()
		if r.err != nil {
			return RoomState{}, r.err
		}
	}
	return st, nil
}

// LeaveRoom leaves a room.
func LeaveRoom(room string) []byte { return oneStr(CodeLeaveRoom, room) }

// ParseLeaveRoom reads the room the server says this client left, from a message without its length.
func ParseLeaveRoom(payload []byte) (string, error) { return parseStr(payload, CodeLeaveRoom) }

func parseStr(payload []byte, code uint32) (string, error) {
	r, err := head(payload, code)
	if err != nil {
		return "", err
	}
	s := r.str()
	if r.err != nil {
		return "", r.err
	}
	return s, nil
}

// SayChatroom says a line in a room.
func SayChatroom(room, text string) []byte {
	return msg(CodeSayChatroom, func(w *writer) { w.str(room); w.str(text) })
}

// RoomMessage is a line said in a room. In the global room the Room is the room the line was said in.
type RoomMessage struct {
	Room     string
	Username string
	Text     string
}

// ParseSayChatroom reads a line said in a room, from a message without its length.
func ParseSayChatroom(payload []byte) (RoomMessage, error) {
	return parseRoomMessage(payload, CodeSayChatroom)
}

// ParseGlobalRoomMessage reads a line of the global room's feed, from a message without its length.
func ParseGlobalRoomMessage(payload []byte) (RoomMessage, error) {
	return parseRoomMessage(payload, CodeGlobalRoomMessage)
}

func parseRoomMessage(payload []byte, code uint32) (RoomMessage, error) {
	r, err := head(payload, code)
	if err != nil {
		return RoomMessage{}, err
	}
	m := RoomMessage{Room: r.str(), Username: r.str(), Text: r.str()}
	if r.err != nil {
		return RoomMessage{}, r.err
	}
	return m, nil
}

// JoinGlobalRoom and LeaveGlobalRoom start and stop the feed of every line said in a public room.
func JoinGlobalRoom() []byte { return msg(CodeJoinGlobalRoom, nil) }

// LeaveGlobalRoom stops the feed JoinGlobalRoom started.
func LeaveGlobalRoom() []byte { return msg(CodeLeaveGlobalRoom, nil) }

// UserJoined is a user who joined a room this client is in.
type UserJoined struct {
	Room string
	User RoomUser
}

// ParseUserJoinedRoom reads it from a message without its length.
func ParseUserJoinedRoom(payload []byte) (UserJoined, error) {
	r, err := head(payload, CodeUserJoinedRoom)
	if err != nil {
		return UserJoined{}, err
	}
	v := UserJoined{Room: r.str()}
	v.User.Username = r.str()
	v.User.Status = r.u32()
	v.User.AvgSpeed = r.u32()
	r.u32() // the number of uploads, which the protocol no longer uses
	r.u32() // unknown, always 0
	v.User.Files, v.User.Folders = r.u32(), r.u32()
	if r.err != nil {
		return UserJoined{}, r.err
	}
	return v, nil // the slots and the country code that follow are not read
}

// RoomUserEvent is a user named beside a room: one who left it, or one added to or removed from a private room's members or operators.
type RoomUserEvent struct {
	Room     string
	Username string
}

func parseRoomUser(payload []byte, code uint32) (RoomUserEvent, error) {
	r, err := head(payload, code)
	if err != nil {
		return RoomUserEvent{}, err
	}
	v := RoomUserEvent{Room: r.str(), Username: r.str()}
	if r.err != nil {
		return RoomUserEvent{}, r.err
	}
	return v, nil
}

// ParseUserLeftRoom reads a user who left a room, from a message without its length.
func ParseUserLeftRoom(payload []byte) (RoomUserEvent, error) {
	return parseRoomUser(payload, CodeUserLeftRoom)
}

// RoomCount is a room with the number of users in it.
type RoomCount struct {
	Name  string
	Users uint32
}

// RoomList is the rooms the server lists: the public ones, the private ones this account owns, the other private ones it is a member of,
// and those it operates.
type RoomList struct {
	Public   []RoomCount
	Owned    []RoomCount
	Private  []RoomCount
	Operated []string
}

// RoomListRequest asks for the list of rooms.
func RoomListRequest() []byte { return msg(CodeRoomList, nil) }

func (r *reader) roomCounts() []RoomCount {
	names := r.strs()
	counts := r.u32s()
	var out []RoomCount
	for i, n := range names {
		c := RoomCount{Name: n}
		if i < len(counts) {
			c.Users = counts[i]
		}
		out = append(out, c)
	}
	return out
}

// ParseRoomList reads the list from a message without its length.
func ParseRoomList(payload []byte) (RoomList, error) {
	r, err := head(payload, CodeRoomList)
	if err != nil {
		return RoomList{}, err
	}
	l := RoomList{Public: r.roomCounts(), Owned: r.roomCounts(), Private: r.roomCounts()}
	if r.left() > 0 {
		l.Operated = r.strs()
	}
	if r.err != nil {
		return RoomList{}, r.err
	}
	return l, nil
}

// Ticker is the line a user shows at the top of a room.
type Ticker struct {
	Username string
	Text     string
}

// RoomTickers are the tickers of a room the client joined.
type RoomTickers struct {
	Room    string
	Tickers []Ticker
}

// ParseRoomTickers reads them from a message without its length.
func ParseRoomTickers(payload []byte) (RoomTickers, error) {
	r, err := head(payload, CodeRoomTickers)
	if err != nil {
		return RoomTickers{}, err
	}
	t := RoomTickers{Room: r.str()}
	n := r.count()
	for i := 0; i < n && r.err == nil; i++ {
		t.Tickers = append(t.Tickers, Ticker{Username: r.str(), Text: r.str()})
	}
	if r.err != nil {
		return RoomTickers{}, r.err
	}
	return t, nil
}

// RoomTicker is one user's ticker in a room, set or, with empty Text, removed.
type RoomTicker struct {
	Room     string
	Username string
	Text     string
}

// ParseRoomTickerAdded reads a ticker set in a room, from a message without its length.
func ParseRoomTickerAdded(payload []byte) (RoomTicker, error) {
	r, err := head(payload, CodeRoomTickerAdded)
	if err != nil {
		return RoomTicker{}, err
	}
	t := RoomTicker{Room: r.str(), Username: r.str(), Text: r.str()}
	if r.err != nil {
		return RoomTicker{}, r.err
	}
	return t, nil
}

// ParseRoomTickerRemoved reads a ticker taken down in a room, from a message without its length.
func ParseRoomTickerRemoved(payload []byte) (RoomTicker, error) {
	v, err := parseRoomUser(payload, CodeRoomTickerRemoved)
	return RoomTicker{Room: v.Room, Username: v.Username}, err
}

// SetRoomTicker sets this client's ticker in a room. An empty text takes it down.
func SetRoomTicker(room, text string) []byte {
	return msg(CodeSetRoomTicker, func(w *writer) { w.str(room); w.str(text) })
}

// The messages that manage a private room. The owner and the operators of a room send them, and the server sends the same to the room.
func AddRoomMember(room, username string) []byte {
	return msg(CodeAddRoomMember, func(w *writer) { w.str(room); w.str(username) })
}

// RemoveRoomMember takes a user out of a private room.
func RemoveRoomMember(room, username string) []byte {
	return msg(CodeRemoveRoomMember, func(w *writer) { w.str(room); w.str(username) })
}

// AddRoomOperator makes a member of a private room an operator of it.
func AddRoomOperator(room, username string) []byte {
	return msg(CodeAddRoomOperator, func(w *writer) { w.str(room); w.str(username) })
}

// RemoveRoomOperator takes the operator rights of a private room away from a user.
func RemoveRoomOperator(room, username string) []byte {
	return msg(CodeRemoveRoomOperator, func(w *writer) { w.str(room); w.str(username) })
}

// CancelRoomMembership leaves a private room for good, and CancelRoomOwnership gives up a private room this account owns.
func CancelRoomMembership(room string) []byte { return oneStr(CodeCancelRoomMembership, room) }

// CancelRoomOwnership gives up a private room this account owns.
func CancelRoomOwnership(room string) []byte { return oneStr(CodeCancelRoomOwnership, room) }

// EnableRoomInvitations says whether other users may add this account to a private room.
func EnableRoomInvitations(enable bool) []byte {
	return msg(CodeEnableRoomInvitations, func(w *writer) { w.bool(enable) })
}

// ParseAddRoomMember and the three after it read what the server says of a private room's members and operators.
func ParseAddRoomMember(payload []byte) (RoomUserEvent, error) {
	return parseRoomUser(payload, CodeAddRoomMember)
}

// ParseRemoveRoomMember reads that a user was taken out of a private room.
func ParseRemoveRoomMember(payload []byte) (RoomUserEvent, error) {
	return parseRoomUser(payload, CodeRemoveRoomMember)
}

// ParseAddRoomOperator reads that a user became an operator of a private room.
func ParseAddRoomOperator(payload []byte) (RoomUserEvent, error) {
	return parseRoomUser(payload, CodeAddRoomOperator)
}

// ParseRemoveRoomOperator reads that a user lost the operator rights of a private room.
func ParseRemoveRoomOperator(payload []byte) (RoomUserEvent, error) {
	return parseRoomUser(payload, CodeRemoveRoomOperator)
}

// ParseRoomMembershipGranted and the three after it read the room this account was added to or removed from, as a member or an operator.
func ParseRoomMembershipGranted(payload []byte) (string, error) {
	return parseStr(payload, CodeRoomMembershipGranted)
}

// ParseRoomMembershipRevoked reads the private room this account was taken out of.
func ParseRoomMembershipRevoked(payload []byte) (string, error) {
	return parseStr(payload, CodeRoomMembershipRevoked)
}

// ParseRoomOperatorshipGranted reads the private room this account became an operator of.
func ParseRoomOperatorshipGranted(payload []byte) (string, error) {
	return parseStr(payload, CodeRoomOperatorshipGranted)
}

// ParseRoomOperatorshipRevoked reads the private room this account lost the operator rights of.
func ParseRoomOperatorshipRevoked(payload []byte) (string, error) {
	return parseStr(payload, CodeRoomOperatorshipRevoked)
}

// ParseCantCreateRoom reads the room the server refused to make, from a message without its length.
func ParseCantCreateRoom(payload []byte) (string, error) {
	return parseStr(payload, CodeCantCreateRoom)
}

// RoomPeople are the members or the operators of a private room.
type RoomPeople struct {
	Room  string
	Users []string
}

// ParseRoomMembers reads the members of a private room, owner left out, from a message without its length.
func ParseRoomMembers(payload []byte) (RoomPeople, error) {
	return parseRoomPeople(payload, CodeRoomMembers)
}

// ParseRoomOperators reads the operators of a private room, from a message without its length.
func ParseRoomOperators(payload []byte) (RoomPeople, error) {
	return parseRoomPeople(payload, CodeRoomOperators)
}

func parseRoomPeople(payload []byte, code uint32) (RoomPeople, error) {
	r, err := head(payload, code)
	if err != nil {
		return RoomPeople{}, err
	}
	p := RoomPeople{Room: r.str(), Users: r.strs()}
	if r.err != nil {
		return RoomPeople{}, r.err
	}
	return p, nil
}
