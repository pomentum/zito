package src

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/pomentum/zito/src/proto"
)

// maxSendName is the longest user, room or item name zito sends. The server's own limits are lower, and it answers with its own refusal.
const maxSendName = 100

// checkName refuses a name with nothing in it, a name that is long, and one with a control character, before it is sent.
func checkName(kind, name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("the " + kind + " has no name")
	}
	if len(name) > maxSendName {
		return errors.New("the " + kind + " name is too long")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return errors.New("the " + kind + " name has a control character in it")
		}
	}
	return nil
}

func checkText(text string) error {
	if text == "" {
		return errors.New("the text is empty")
	}
	if len(text) > proto.MaxString {
		return errors.New("the text is too long")
	}
	return nil
}

// send writes a message that has no answer.
func (s *Session) send1(frame []byte, err error) error {
	if err != nil {
		return err
	}
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return errEnded
	}
	return s.write(frame)
}

// Watch asks the server to tell this client each change of a user's status, which arrive as events, and gives what the server knows of the
// user now. A user who does not exist has Exists false.
func (s *Session) Watch(ctx context.Context, username string) (proto.Watched, error) {
	if err := checkName("user", username); err != nil {
		return proto.Watched{}, err
	}
	return call[proto.Watched](ctx, s, proto.CodeWatchUser, username, proto.WatchUser(username))
}

// Unwatch stops the changes of a user's status.
func (s *Session) Unwatch(username string) error {
	return s.send1(proto.UnwatchUser(username), checkName("user", username))
}

// UserStatus asks for a user's status.
func (s *Session) UserStatus(ctx context.Context, username string) (proto.UserStatus, error) {
	if err := checkName("user", username); err != nil {
		return proto.UserStatus{}, err
	}
	return call[proto.UserStatus](ctx, s, proto.CodeGetUserStatus, username, proto.GetUserStatus(username))
}

// UserStats asks for a user's statistics: the speed of their uploads and how much they share.
func (s *Session) UserStats(ctx context.Context, username string) (proto.UserStats, error) {
	if err := checkName("user", username); err != nil {
		return proto.UserStats{}, err
	}
	return call[proto.UserStats](ctx, s, proto.CodeGetUserStats, username, proto.GetUserStats(username))
}

// Interests asks for what a user likes and hates.
func (s *Session) Interests(ctx context.Context, username string) (proto.Interests, error) {
	if err := checkName("user", username); err != nil {
		return proto.Interests{}, err
	}
	return call[proto.Interests](ctx, s, proto.CodeUserInterests, username, proto.UserInterestsRequest(username))
}

// Message sends a private message. The server keeps it for a user who is offline.
func (s *Session) Message(username, text string) error {
	if err := checkName("user", username); err != nil {
		return err
	}
	return s.send1(proto.MessageUser(username, text), checkText(text))
}

// MessageMany sends one private message to several users.
func (s *Session) MessageMany(usernames []string, text string) error {
	if len(usernames) == 0 || len(usernames) > 100 {
		return errors.New("a message goes to between 1 and 100 users")
	}
	for _, u := range usernames {
		if err := checkName("user", u); err != nil {
			return err
		}
	}
	return s.send1(proto.MessageUsers(usernames, text), checkText(text))
}

// Rooms asks for the list of rooms.
func (s *Session) Rooms(ctx context.Context) (proto.RoomList, error) {
	return call[proto.RoomList](ctx, s, proto.CodeRoomList, "", proto.RoomListRequest())
}

// Join joins a room and gives its users. A room that does not exist is made, as a private one when private is set. The lines said in it,
// and the users who come and go, arrive as events.
func (s *Session) Join(ctx context.Context, room string, private bool) (proto.RoomState, error) {
	if err := checkName("room", room); err != nil {
		return proto.RoomState{}, err
	}
	return call[proto.RoomState](ctx, s, proto.CodeJoinRoom, room, proto.JoinRoom(room, private))
}

// Leave leaves a room.
func (s *Session) Leave(ctx context.Context, room string) error {
	if err := checkName("room", room); err != nil {
		return err
	}
	_, err := call[roomLeft](ctx, s, proto.CodeLeaveRoom, room, proto.LeaveRoom(room))
	return err
}

// Say says a line in a room this client joined.
func (s *Session) Say(room, text string) error {
	if err := checkName("room", room); err != nil {
		return err
	}
	return s.send1(proto.SayChatroom(room, text), checkText(text))
}

// SetTicker sets this client's ticker in a room. An empty text takes it down.
func (s *Session) SetTicker(room, text string) error {
	return s.send1(proto.SetRoomTicker(room, text), checkName("room", room))
}

// JoinGlobal starts the feed of every line said in a public room, which arrives as GlobalRoomMessage events. LeaveGlobal stops it.
func (s *Session) JoinGlobal() error { return s.send1(proto.JoinGlobalRoom(), nil) }

// LeaveGlobal stops the feed that JoinGlobal started.
func (s *Session) LeaveGlobal() error { return s.send1(proto.LeaveGlobalRoom(), nil) }

// The owner of a private room, and its operators, manage who is in it. The server answers with an event of the room.
func (s *Session) AddMember(room, username string) error {
	return s.send1(proto.AddRoomMember(room, username), checkPair(room, username))
}

// RemoveMember takes a user out of a private room.
func (s *Session) RemoveMember(room, username string) error {
	return s.send1(proto.RemoveRoomMember(room, username), checkPair(room, username))
}

// AddOperator makes a member of a private room an operator of it.
func (s *Session) AddOperator(room, username string) error {
	return s.send1(proto.AddRoomOperator(room, username), checkPair(room, username))
}

// RemoveOperator takes the operator rights of a private room away from a user.
func (s *Session) RemoveOperator(room, username string) error {
	return s.send1(proto.RemoveRoomOperator(room, username), checkPair(room, username))
}

// CancelMembership leaves a private room for good. CancelOwnership gives up a private room this account owns.
func (s *Session) CancelMembership(room string) error {
	return s.send1(proto.CancelRoomMembership(room), checkName("room", room))
}

// CancelOwnership gives up a private room this account owns.
func (s *Session) CancelOwnership(room string) error {
	return s.send1(proto.CancelRoomOwnership(room), checkName("room", room))
}

// AllowInvitations says whether other users may add this account to a private room.
func (s *Session) AllowInvitations(allow bool) error {
	return s.send1(proto.EnableRoomInvitations(allow), nil)
}

func checkPair(room, username string) error {
	if err := checkName("room", room); err != nil {
		return err
	}
	return checkName("user", username)
}

// Like, Unlike, Hate and Unhate change the interests the server holds for this account.
func (s *Session) Like(item string) error {
	return s.send1(proto.AddThingILike(item), checkName("item", item))
}

// Unlike takes an item out of what this account likes.
func (s *Session) Unlike(item string) error {
	return s.send1(proto.RemoveThingILike(item), checkName("item", item))
}

// Hate adds an item to what this account dislikes.
func (s *Session) Hate(item string) error {
	return s.send1(proto.AddThingIHate(item), checkName("item", item))
}

// Unhate takes an item out of what this account dislikes.
func (s *Session) Unhate(item string) error {
	return s.send1(proto.RemoveThingIHate(item), checkName("item", item))
}

// Recommendations asks for what the server recommends to this account from its interests.
func (s *Session) Recommendations(ctx context.Context) (proto.Recommendations, error) {
	return call[proto.Recommendations](ctx, s, proto.CodeRecommendations, "", proto.RecommendationsRequest())
}

// GlobalRecommendations asks for what the whole network likes most.
func (s *Session) GlobalRecommendations(ctx context.Context) (proto.Recommendations, error) {
	return call[proto.Recommendations](ctx, s, proto.CodeGlobalRecommendations, "", proto.GlobalRecommendationsRequest())
}

// SimilarUsers asks for the users whose interests are like this account's.
func (s *Session) SimilarUsers(ctx context.Context) ([]proto.RatedUser, error) {
	return call[[]proto.RatedUser](ctx, s, proto.CodeSimilarUsers, "", proto.SimilarUsersRequest())
}

// ItemRecommendations asks for what the server recommends beside an item.
func (s *Session) ItemRecommendations(ctx context.Context, item string) (proto.ItemRecommendations, error) {
	if err := checkName("item", item); err != nil {
		return proto.ItemRecommendations{}, err
	}
	return call[proto.ItemRecommendations](ctx, s, proto.CodeItemRecommendations, item, proto.ItemRecommendationsRequest(item))
}

// ItemSimilarUsers asks for the users who like an item.
func (s *Session) ItemSimilarUsers(ctx context.Context, item string) (proto.ItemUsers, error) {
	if err := checkName("item", item); err != nil {
		return proto.ItemUsers{}, err
	}
	return call[proto.ItemUsers](ctx, s, proto.CodeItemSimilarUsers, item, proto.ItemSimilarUsersRequest(item))
}

// Privileges asks how much time of privileges this account has left.
func (s *Session) Privileges(ctx context.Context) (time.Duration, error) {
	p, err := call[privilege](ctx, s, proto.CodeCheckPrivileges, "", proto.CheckPrivilegesRequest())
	return p.Remaining, err
}

// PrivilegedUsers gives the users who have privileges. The server sends the list by itself at login and does not answer a request for it
// (seen on the real server, 2026-12-12), so the list it last sent is given when there is one, and a request is made only when none came.
func (s *Session) PrivilegedUsers(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	if s.hasPrivileged {
		out := append([]string(nil), s.privileged...)
		s.mu.Unlock()
		return out, nil
	}
	s.mu.Unlock()
	p, err := call[PrivilegedUsers](ctx, s, proto.CodePrivilegedUsers, "", proto.PrivilegedUsersRequest())
	return p.Users, err
}

// GivePrivileges gives days of this account's privileges to a user.
func (s *Session) GivePrivileges(username string, days uint32) error {
	if days == 0 {
		return errors.New("a gift of privileges is of at least one day")
	}
	return s.send1(proto.GivePrivileges(username, days), checkName("user", username))
}

// WishlistInterval is the time the server asked between two wishlist searches, or 0 while it has not said. A program sends its wishlist,
// one Wishlist call for each search, at that pace.
func (s *Session) WishlistInterval() time.Duration { return time.Duration(s.wishlist.Load()) }

// SearchUser searches the files one user shares. The answers arrive as those of Search do.
func (s *Session) SearchUser(ctx context.Context, username, query string, token uint32) (<-chan proto.SearchResponse, error) {
	if err := checkName("user", username); err != nil {
		return nil, err
	}
	return s.startSearch(ctx, query, token, func(q string) []byte { return proto.UserSearch(username, token, q) })
}

// SearchRoom searches the files of the users of a room this client is in.
func (s *Session) SearchRoom(ctx context.Context, room, query string, token uint32) (<-chan proto.SearchResponse, error) {
	if err := checkName("room", room); err != nil {
		return nil, err
	}
	return s.startSearch(ctx, query, token, func(q string) []byte { return proto.RoomSearch(room, token, q) })
}

// Wishlist sends one search of a wishlist. The server asks for it once in WishlistInterval.
func (s *Session) Wishlist(ctx context.Context, query string, token uint32) (<-chan proto.SearchResponse, error) {
	return s.startSearch(ctx, query, token, func(q string) []byte { return proto.WishlistSearch(token, q) })
}
