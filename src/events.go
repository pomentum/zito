package src

import (
	"context"
	"errors"
	"time"

	"github.com/pomentum/zito/src/proto"
)

// Event is what the server tells this client without being asked, or what it tells again after a change. Session.Events delivers them. A
// program reads the type of each: proto.RoomMessage, proto.UserJoined, proto.PrivateMessage, proto.UserStatus, proto.UserStats,
// proto.RoomList, proto.RoomTickers, TickerAdded, TickerRemoved, UserLeft, GlobalRoomMessage, RoomMemberAdded, RoomMemberRemoved,
// RoomOperatorAdded, RoomOperatorRemoved, MembershipGranted, MembershipRevoked, OperatorshipGranted, OperatorshipRevoked,
// CantCreateRoom, AdminMessage, WishlistInterval, PrivilegedUsers, RoomPeople and Uploaded.
type Event = any

// The events that are not a type of proto: a line, a user or a room named, with what happened to it.
type (
	// TickerAdded is a ticker set in a room.
	TickerAdded proto.RoomTicker
	// TickerRemoved is a ticker taken down in a room.
	TickerRemoved proto.RoomTicker
	// UserLeft is a user who left a room this client is in.
	UserLeft proto.RoomUserEvent
	// GlobalRoomMessage is a line of the global room's feed.
	GlobalRoomMessage proto.RoomMessage
	// RoomMemberAdded and the three after it are changes of a private room's members and operators.
	RoomMemberAdded     proto.RoomUserEvent
	RoomMemberRemoved   proto.RoomUserEvent
	RoomOperatorAdded   proto.RoomUserEvent
	RoomOperatorRemoved proto.RoomUserEvent
	// MembershipGranted and the three after it say this account became, or stopped being, a member or an operator of a private room.
	MembershipGranted   struct{ Room string }
	MembershipRevoked   struct{ Room string }
	OperatorshipGranted struct{ Room string }
	OperatorshipRevoked struct{ Room string }
	// CantCreateRoom is a room the server refused to make, because a private room of that name exists.
	CantCreateRoom struct{ Room string }
	// AdminMessage is a message from the server's admins.
	AdminMessage struct{ Text string }
	// WishlistInterval is the time the server asks between two wishlist searches.
	WishlistInterval struct{ Every time.Duration }
	// PrivilegedUsers are the users who have privileges.
	PrivilegedUsers struct{ Users []string }
	// RoomPeople are the members or the operators of a private room.
	RoomPeople = proto.RoomPeople
)

// eventBuffer is how many events wait for a program to read them.
const eventBuffer = 256

// replyWait is how long a request waits for the server's answer.
const replyWait = 20 * time.Second

// ErrNoReply is a request the server did not answer in time.
var ErrNoReply = errors.New("the Soulseek server did not answer in time")

// roomLeft is the server's answer to LeaveRoom.
type roomLeft struct{ Room string }

// privilege is the server's answer to CheckPrivileges.
type privilege struct{ Remaining time.Duration }

type waitKey struct {
	code uint32
	key  string
}

// reply is one kind of message the server sends: how to read it, the key of the request it answers, and whether it is told to the program
// as an event when no request waits for it.
type reply struct {
	parse func(payload []byte) (key string, v any, err error)
	event bool
}

// of makes a reply from a reader of one type and the function that gives its key.
func of[T any](read func([]byte) (T, error), key func(T) string, event bool) reply {
	return reply{event: event, parse: func(p []byte) (string, any, error) {
		v, err := read(p)
		if err != nil {
			return "", nil, err
		}
		if key == nil {
			return "", v, nil
		}
		return key(v), v, nil
	}}
}

var replies = map[uint32]reply{
	proto.CodeWatchUser:             of(proto.ParseWatchUser, func(v proto.Watched) string { return v.Username }, false),
	proto.CodeGetUserStatus:         of(proto.ParseUserStatus, func(v proto.UserStatus) string { return v.Username }, true),
	proto.CodeGetUserStats:          of(proto.ParseUserStats, func(v proto.UserStats) string { return v.Username }, true),
	proto.CodeUserInterests:         of(proto.ParseUserInterests, func(v proto.Interests) string { return v.Username }, false),
	proto.CodeRecommendations:       of(proto.ParseRecommendations, nil, false),
	proto.CodeGlobalRecommendations: of(proto.ParseRecommendations, nil, false),
	proto.CodeSimilarUsers:          of(proto.ParseSimilarUsers, nil, false),
	proto.CodeItemRecommendations:   of(proto.ParseItemRecommendations, func(v proto.ItemRecommendations) string { return v.Item }, false),
	proto.CodeItemSimilarUsers:      of(proto.ParseItemSimilarUsers, func(v proto.ItemUsers) string { return v.Item }, false),
	proto.CodeMessageUser:           of(proto.ParsePrivateMessage, nil, true),
	proto.CodeSayChatroom:           of(proto.ParseSayChatroom, nil, true),
	proto.CodeJoinRoom:              of(proto.ParseJoinRoom, func(v proto.RoomState) string { return v.Room }, false),
	proto.CodeUserJoinedRoom:        of(proto.ParseUserJoinedRoom, nil, true),
	proto.CodeRoomList:              of(proto.ParseRoomList, nil, true),
	proto.CodeRoomTickers:           of(proto.ParseRoomTickers, nil, true),
	proto.CodeRoomMembers:           of(proto.ParseRoomMembers, func(v proto.RoomPeople) string { return v.Room }, true),
	proto.CodeRoomOperators:         of(proto.ParseRoomOperators, func(v proto.RoomPeople) string { return v.Room }, true),
}

func init() {
	// the replies whose event is a type of this package
	replies[proto.CodeLeaveRoom] = of(func(p []byte) (roomLeft, error) {
		room, err := proto.ParseLeaveRoom(p)
		return roomLeft{room}, err
	}, func(v roomLeft) string { return v.Room }, false)
	replies[proto.CodeUserLeftRoom] = of(func(p []byte) (UserLeft, error) { v, err := proto.ParseUserLeftRoom(p); return UserLeft(v), err }, nil, true)
	replies[proto.CodeRoomTickerAdded] = of(func(p []byte) (TickerAdded, error) {
		v, err := proto.ParseRoomTickerAdded(p)
		return TickerAdded(v), err
	}, nil, true)
	replies[proto.CodeRoomTickerRemoved] = of(func(p []byte) (TickerRemoved, error) {
		v, err := proto.ParseRoomTickerRemoved(p)
		return TickerRemoved(v), err
	}, nil, true)
	replies[proto.CodeGlobalRoomMessage] = of(func(p []byte) (GlobalRoomMessage, error) {
		v, err := proto.ParseGlobalRoomMessage(p)
		return GlobalRoomMessage(v), err
	}, nil, true)
	replies[proto.CodeAddRoomMember] = of(func(p []byte) (RoomMemberAdded, error) {
		v, err := proto.ParseAddRoomMember(p)
		return RoomMemberAdded(v), err
	}, nil, true)
	replies[proto.CodeRemoveRoomMember] = of(func(p []byte) (RoomMemberRemoved, error) {
		v, err := proto.ParseRemoveRoomMember(p)
		return RoomMemberRemoved(v), err
	}, nil, true)
	replies[proto.CodeAddRoomOperator] = of(func(p []byte) (RoomOperatorAdded, error) {
		v, err := proto.ParseAddRoomOperator(p)
		return RoomOperatorAdded(v), err
	}, nil, true)
	replies[proto.CodeRemoveRoomOperator] = of(func(p []byte) (RoomOperatorRemoved, error) {
		v, err := proto.ParseRemoveRoomOperator(p)
		return RoomOperatorRemoved(v), err
	}, nil, true)
	replies[proto.CodeRoomMembershipGranted] = of(func(p []byte) (MembershipGranted, error) {
		v, err := proto.ParseRoomMembershipGranted(p)
		return MembershipGranted{v}, err
	}, nil, true)
	replies[proto.CodeRoomMembershipRevoked] = of(func(p []byte) (MembershipRevoked, error) {
		v, err := proto.ParseRoomMembershipRevoked(p)
		return MembershipRevoked{v}, err
	}, nil, true)
	replies[proto.CodeRoomOperatorshipGranted] = of(func(p []byte) (OperatorshipGranted, error) {
		v, err := proto.ParseRoomOperatorshipGranted(p)
		return OperatorshipGranted{v}, err
	}, nil, true)
	replies[proto.CodeRoomOperatorshipRevoked] = of(func(p []byte) (OperatorshipRevoked, error) {
		v, err := proto.ParseRoomOperatorshipRevoked(p)
		return OperatorshipRevoked{v}, err
	}, nil, true)
	replies[proto.CodeCantCreateRoom] = of(func(p []byte) (CantCreateRoom, error) {
		v, err := proto.ParseCantCreateRoom(p)
		return CantCreateRoom{v}, err
	}, nil, true)
	replies[proto.CodeAdminMessage] = of(func(p []byte) (AdminMessage, error) {
		v, err := proto.ParseAdminMessage(p)
		return AdminMessage{v}, err
	}, nil, true)
	replies[proto.CodeWishlistInterval] = of(func(p []byte) (WishlistInterval, error) {
		v, err := proto.ParseWishlistInterval(p)
		return WishlistInterval{time.Duration(v) * time.Second}, err
	}, nil, true)
	replies[proto.CodePrivilegedUsers] = of(func(p []byte) (PrivilegedUsers, error) {
		v, err := proto.ParsePrivilegedUsers(p)
		return PrivilegedUsers{v}, err
	}, nil, true)
	replies[proto.CodeCheckPrivileges] = of(func(p []byte) (privilege, error) {
		v, err := proto.ParseCheckPrivileges(p)
		return privilege{time.Duration(v) * time.Second}, err
	}, nil, false)
}

// dispatch hands what the server sent to the request that waits for it, or, when none does and the message is one the program should hear
// of, to the events.
func (s *Session) dispatch(code uint32, payload []byte) {
	switch code {
	case proto.CodeParentMinSpeed:
		if v, err := proto.ParseParentMinSpeed(payload); err == nil {
			s.parentMin.Store(v)
		}
		return
	case proto.CodeParentSpeedRatio:
		if v, err := proto.ParseParentSpeedRatio(payload); err == nil {
			s.parentRatio.Store(v)
		}
		return
	}
	r, ok := replies[code]
	if !ok {
		return
	}
	key, v, err := r.parse(payload)
	if err != nil {
		return
	}
	switch e := v.(type) {
	case WishlistInterval:
		s.wishlist.Store(int64(e.Every))
	case PrivilegedUsers:
		s.mu.Lock()
		s.privileged, s.hasPrivileged = append([]string(nil), e.Users...), true
		s.mu.Unlock()
	}
	if s.reply(waitKey{code, key}, v) || !r.event {
		return
	}
	s.push(v)
	if m, ok := v.(proto.PrivateMessage); ok {
		// the server sends the message again until it is told it arrived; it arrived once it is among the events
		go func() { _ = s.write(proto.MessageAcked(m.ID)) }()
	}
}

// reply gives a message to the requests that wait for it, and says whether one did.
func (s *Session) reply(k waitKey, v any) bool {
	s.mu.Lock()
	list := s.waiters[k]
	delete(s.waiters, k)
	s.mu.Unlock()
	for _, w := range list {
		w <- v
	}
	return len(list) > 0
}

// push puts an event where a program reads it. A program that does not read leaves the events full: the oldest is dropped and counted, and
// the session never waits.
func (s *Session) push(v Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	for {
		select {
		case s.events <- v:
			return
		default:
		}
		select {
		case <-s.events:
			s.dropped.Add(1)
		default:
		}
	}
}

// Events gives what the server tells this client without being asked. The channel is closed when the session ends. A program that reads
// too slowly loses the oldest events, and Stats counts them.
func (s *Session) Events() <-chan Event { return s.events }

// ask sends a request and waits for the server's answer to it.
func (s *Session) ask(ctx context.Context, code uint32, key string, frame []byte) (any, error) {
	w := make(chan any, 1)
	k := waitKey{code, key}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, errEnded
	}
	if len(s.waiters[k]) >= maxWaiters {
		s.mu.Unlock()
		return nil, errors.New("too many identical requests are waiting for the server")
	}
	s.waiters[k] = append(s.waiters[k], w)
	s.mu.Unlock()
	forget := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		list := s.waiters[k]
		for i, c := range list {
			if c == w {
				list = append(list[:i], list[i+1:]...)
				break
			}
		}
		if len(list) == 0 {
			delete(s.waiters, k)
		} else {
			s.waiters[k] = list
		}
	}
	if err := s.write(frame); err != nil {
		forget()
		return nil, err
	}
	timer := time.NewTimer(replyWait)
	defer timer.Stop()
	select {
	case v := <-w:
		return v, nil
	case <-timer.C:
		forget()
		return nil, ErrNoReply
	case <-ctx.Done():
		forget()
		return nil, ctx.Err()
	case <-s.ctx.Done():
		forget()
		return nil, errEnded
	}
}

// maxWaiters is how many identical requests wait for one answer at once.
const maxWaiters = 16

var errEnded = errors.New("the Soulseek session has ended")

// call asks and reads the answer as a type.
func call[T any](ctx context.Context, s *Session, code uint32, key string, frame []byte) (T, error) {
	var zero T
	v, err := s.ask(ctx, code, key, frame)
	if err != nil {
		return zero, err
	}
	t, ok := v.(T)
	if !ok {
		return zero, errors.New("the Soulseek server's answer was not the one asked for")
	}
	return t, nil
}
