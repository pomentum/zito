package proto

// The codes of the server messages about users, private messages, interests, privileges and the other searches.
const (
	CodeWatchUser              = 5
	CodeUnwatchUser            = 6
	CodeGetUserStatus          = 7
	CodeMessageUser            = 22
	CodeMessageAcked           = 23
	CodeServerPing             = 32
	CodeGetUserStats           = 36
	CodeUserSearch             = 42
	CodeAddThingILike          = 51
	CodeRemoveThingILike       = 52
	CodeRecommendations        = 54
	CodeGlobalRecommendations  = 56
	CodeUserInterests          = 57
	CodeAdminMessage           = 66
	CodePrivilegedUsers        = 69
	CodeParentMinSpeed         = 83
	CodeParentSpeedRatio       = 84
	CodeCheckPrivileges        = 92
	CodeWishlistSearch         = 103
	CodeWishlistInterval       = 104
	CodeSimilarUsers           = 110
	CodeItemRecommendations    = 111
	CodeItemSimilarUsers       = 112
	CodeAddThingIHate          = 117
	CodeRemoveThingIHate       = 118
	CodeRoomSearch             = 120
	CodeSendUploadSpeed        = 121
	CodeGivePrivileges         = 123
	CodeMessageUsers           = 149
	CodeChangePasswordResponse = 142
)

// The statuses of a user.
const (
	StatusOffline = 0
	StatusAway    = 1
)

func oneStr(code uint32, s string) []byte { return msg(code, func(w *writer) { w.str(s) }) }

// WatchUser asks the server to tell this client each change of a user's status.
func WatchUser(username string) []byte { return oneStr(CodeWatchUser, username) }

// UnwatchUser stops what WatchUser asked for.
func UnwatchUser(username string) []byte { return oneStr(CodeUnwatchUser, username) }

// GetUserStatus asks for a user's status.
func GetUserStatus(username string) []byte { return oneStr(CodeGetUserStatus, username) }

// GetUserStats asks for a user's statistics.
func GetUserStats(username string) []byte { return oneStr(CodeGetUserStats, username) }

// Watched is the server's answer to WatchUser. When the user does not exist, only Username and Exists=false are set.
type Watched struct {
	Username string
	Exists   bool
	Status   uint32
	AvgSpeed uint32 // bytes a second
	Files    uint32
	Folders  uint32
}

// ParseWatchUser reads the answer from a message without its length.
func ParseWatchUser(payload []byte) (Watched, error) {
	r, err := head(payload, CodeWatchUser)
	if err != nil {
		return Watched{}, err
	}
	w := Watched{Username: r.str(), Exists: r.bool()}
	if w.Exists {
		w.Status = r.u32()
		w.AvgSpeed = r.u32()
		r.u32() // the number of uploads, which the protocol no longer uses
		r.u32() // unknown, always 0
		w.Files = r.u32()
		w.Folders = r.u32()
		// a country code may follow: it is deprecated and is not read
	}
	if r.err != nil {
		return Watched{}, r.err
	}
	return w, nil
}

// UserStatus is a user's status, as the server answers GetUserStatus or tells it of a user this client watches.
type UserStatus struct {
	Username   string
	Status     uint32 // StatusOffline, StatusAway or StatusOnline
	Privileged bool
}

// ParseUserStatus reads it from a message without its length.
func ParseUserStatus(payload []byte) (UserStatus, error) {
	r, err := head(payload, CodeGetUserStatus)
	if err != nil {
		return UserStatus{}, err
	}
	s := UserStatus{Username: r.str(), Status: r.u32(), Privileged: r.bool()}
	if r.err != nil {
		return UserStatus{}, r.err
	}
	return s, nil
}

// UserStats is what the server says of a user's sharing.
type UserStats struct {
	Username string
	AvgSpeed uint32 // bytes a second
	Files    uint32
	Folders  uint32
}

// ParseUserStats reads it from a message without its length.
func ParseUserStats(payload []byte) (UserStats, error) {
	r, err := head(payload, CodeGetUserStats)
	if err != nil {
		return UserStats{}, err
	}
	s := UserStats{Username: r.str(), AvgSpeed: r.u32()}
	r.u32() // the number of uploads, which the protocol no longer uses
	r.u32() // unknown, always 0
	s.Files = r.u32()
	s.Folders = r.u32()
	if r.err != nil {
		return UserStats{}, r.err
	}
	return s, nil
}

// MessageUser sends a private message.
func MessageUser(username, text string) []byte {
	return msg(CodeMessageUser, func(w *writer) { w.str(username); w.str(text) })
}

// MessageUsers sends one private message to several users.
func MessageUsers(usernames []string, text string) []byte {
	return msg(CodeMessageUsers, func(w *writer) { w.strs(usernames); w.str(text) })
}

// MessageAcked tells the server a private message arrived, by its id: without it, the server sends the message again.
func MessageAcked(id uint32) []byte { return msg(CodeMessageAcked, func(w *writer) { w.u32(id) }) }

// PrivateMessage is a private message from a user. New is false when the server sends again a message not yet acknowledged.
type PrivateMessage struct {
	ID       uint32
	Time     uint32 // seconds since 1970
	Username string
	Text     string
	New      bool
}

// ParsePrivateMessage reads it from a message without its length.
func ParsePrivateMessage(payload []byte) (PrivateMessage, error) {
	r, err := head(payload, CodeMessageUser)
	if err != nil {
		return PrivateMessage{}, err
	}
	m := PrivateMessage{ID: r.u32(), Time: r.u32(), Username: r.str(), Text: r.str(), New: r.bool()}
	if r.err != nil {
		return PrivateMessage{}, r.err
	}
	return m, nil
}

// UserInterestsRequest asks for what a user likes and hates.
func UserInterestsRequest(username string) []byte { return oneStr(CodeUserInterests, username) }

// Interests is what a user likes and hates.
type Interests struct {
	Username string
	Likes    []string
	Hates    []string
}

// ParseUserInterests reads it from a message without its length.
func ParseUserInterests(payload []byte) (Interests, error) {
	r, err := head(payload, CodeUserInterests)
	if err != nil {
		return Interests{}, err
	}
	in := Interests{Username: r.str(), Likes: r.strs(), Hates: r.strs()}
	if r.err != nil {
		return Interests{}, r.err
	}
	return in, nil
}

// AddThingILike, RemoveThingILike, AddThingIHate and RemoveThingIHate change this client's interests.
func AddThingILike(item string) []byte { return oneStr(CodeAddThingILike, item) }

// RemoveThingILike takes an item out of this client's likes.
func RemoveThingILike(item string) []byte { return oneStr(CodeRemoveThingILike, item) }

// AddThingIHate adds an item to this client's dislikes.
func AddThingIHate(item string) []byte { return oneStr(CodeAddThingIHate, item) }

// RemoveThingIHate takes an item out of this client's dislikes.
func RemoveThingIHate(item string) []byte { return oneStr(CodeRemoveThingIHate, item) }

// RecommendationsRequest, GlobalRecommendationsRequest and SimilarUsersRequest take no field.
func RecommendationsRequest() []byte { return msg(CodeRecommendations, nil) }

// GlobalRecommendationsRequest asks for the recommendations of the whole network.
func GlobalRecommendationsRequest() []byte { return msg(CodeGlobalRecommendations, nil) }

// SimilarUsersRequest asks for the users whose interests are like this client's.
func SimilarUsersRequest() []byte { return msg(CodeSimilarUsers, nil) }

// ItemRecommendationsRequest and ItemSimilarUsersRequest ask about one item.
func ItemRecommendationsRequest(item string) []byte { return oneStr(CodeItemRecommendations, item) }

// ItemSimilarUsersRequest asks for the users who like one item.
func ItemSimilarUsersRequest(item string) []byte { return oneStr(CodeItemSimilarUsers, item) }

// Scored is an item with the number of users who recommend it, which is negative for what is not recommended.
type Scored struct {
	Item  string
	Score int32
}

// Recommendations are the items the server recommends, and those it advises against.
type Recommendations struct {
	Recommended []Scored
	Unwanted    []Scored
}

func (r *reader) scored() []Scored {
	n := r.count()
	var out []Scored
	for i := 0; i < n && r.err == nil; i++ {
		out = append(out, Scored{Item: r.str(), Score: r.i32()})
	}
	return out
}

// ParseRecommendations reads the answer to RecommendationsRequest or GlobalRecommendationsRequest from a message without its length.
func ParseRecommendations(payload []byte) (Recommendations, error) {
	code, err := Code(payload)
	if err != nil {
		return Recommendations{}, err
	}
	if code != CodeRecommendations && code != CodeGlobalRecommendations {
		return Recommendations{}, codeError(CodeRecommendations, code)
	}
	r, err := head(payload, code)
	if err != nil {
		return Recommendations{}, err
	}
	rec := Recommendations{Recommended: r.scored(), Unwanted: r.scored()}
	if r.err != nil {
		return Recommendations{}, r.err
	}
	return rec, nil
}

// ItemRecommendations are the items the server recommends beside one item.
type ItemRecommendations struct {
	Item        string
	Recommended []Scored
}

// ParseItemRecommendations reads it from a message without its length.
func ParseItemRecommendations(payload []byte) (ItemRecommendations, error) {
	r, err := head(payload, CodeItemRecommendations)
	if err != nil {
		return ItemRecommendations{}, err
	}
	v := ItemRecommendations{Item: r.str(), Recommended: r.scored()}
	if r.err != nil {
		return ItemRecommendations{}, r.err
	}
	return v, nil
}

// RatedUser is a user the server says is like this client's, with a rating.
type RatedUser struct {
	Username string
	Rating   uint32
}

// ParseSimilarUsers reads the answer to SimilarUsersRequest from a message without its length.
func ParseSimilarUsers(payload []byte) ([]RatedUser, error) {
	r, err := head(payload, CodeSimilarUsers)
	if err != nil {
		return nil, err
	}
	n := r.count()
	var out []RatedUser
	for i := 0; i < n && r.err == nil; i++ {
		out = append(out, RatedUser{Username: r.str(), Rating: r.u32()})
	}
	if r.err != nil {
		return nil, r.err
	}
	return out, nil
}

// ItemUsers are the users who like an item.
type ItemUsers struct {
	Item  string
	Users []string
}

// ParseItemSimilarUsers reads the answer to ItemSimilarUsersRequest from a message without its length.
func ParseItemSimilarUsers(payload []byte) (ItemUsers, error) {
	r, err := head(payload, CodeItemSimilarUsers)
	if err != nil {
		return ItemUsers{}, err
	}
	v := ItemUsers{Item: r.str(), Users: r.strs()}
	if r.err != nil {
		return ItemUsers{}, r.err
	}
	return v, nil
}

// CheckPrivilegesRequest asks how much time of privileges this account has.
func CheckPrivilegesRequest() []byte { return msg(CodeCheckPrivileges, nil) }

// ParseCheckPrivileges reads the seconds of privilege left, from a message without its length.
func ParseCheckPrivileges(payload []byte) (uint32, error) {
	return parseU32(payload, CodeCheckPrivileges)
}

// PrivilegedUsersRequest asks for the users who have privileges.
func PrivilegedUsersRequest() []byte { return msg(CodePrivilegedUsers, nil) }

// ParsePrivilegedUsers reads the list from a message without its length.
func ParsePrivilegedUsers(payload []byte) ([]string, error) {
	r, err := head(payload, CodePrivilegedUsers)
	if err != nil {
		return nil, err
	}
	users := r.strs()
	if r.err != nil {
		return nil, r.err
	}
	return users, nil
}

// GivePrivileges gives days of this account's privileges to a user.
func GivePrivileges(username string, days uint32) []byte {
	return msg(CodeGivePrivileges, func(w *writer) { w.str(username); w.u32(days) })
}

func parseU32(payload []byte, code uint32) (uint32, error) {
	r, err := head(payload, code)
	if err != nil {
		return 0, err
	}
	v := r.u32()
	if r.err != nil {
		return 0, r.err
	}
	return v, nil
}

// UserSearch sends a search of one user's files.
func UserSearch(username string, token uint32, query string) []byte {
	return msg(CodeUserSearch, func(w *writer) { w.str(username); w.u32(token); w.str(query) })
}

// RoomSearch sends a search of the files of the users of a room.
func RoomSearch(room string, token uint32, query string) []byte {
	return msg(CodeRoomSearch, func(w *writer) { w.str(room); w.u32(token); w.str(query) })
}

// WishlistSearch sends one search of a wishlist.
func WishlistSearch(token uint32, query string) []byte {
	return msg(CodeWishlistSearch, func(w *writer) { w.u32(token); w.str(query) })
}

// ParseWishlistInterval reads the seconds the server asks between two wishlist searches, from a message without its length.
func ParseWishlistInterval(payload []byte) (uint32, error) {
	return parseU32(payload, CodeWishlistInterval)
}

// ServerPing is the message that keeps the server connection in use. The server no longer answers it.
func ServerPing() []byte { return msg(CodeServerPing, nil) }

// SendUploadSpeed tells the server the speed of an upload that ended, in bytes a second.
func SendUploadSpeed(speed uint32) []byte {
	return msg(CodeSendUploadSpeed, func(w *writer) { w.u32(speed) })
}

// ParseAdminMessage reads a message from the server's admins, from a message without its length.
func ParseAdminMessage(payload []byte) (string, error) {
	r, err := head(payload, CodeAdminMessage)
	if err != nil {
		return "", err
	}
	s := r.str()
	if r.err != nil {
		return "", r.err
	}
	return s, nil
}

// ParseParentMinSpeed and ParseParentSpeedRatio read the server's rule for who may take children in the distributed network.
func ParseParentMinSpeed(payload []byte) (uint32, error) {
	return parseU32(payload, CodeParentMinSpeed)
}

// ParseParentSpeedRatio reads the server's ratio of upload speed to children, from a message without its length.
func ParseParentSpeedRatio(payload []byte) (uint32, error) {
	return parseU32(payload, CodeParentSpeedRatio)
}
