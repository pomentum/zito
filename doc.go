// Package zito is a lightweight client for the Soulseek peer-to-peer protocol (ADR-0003). It logs in, searches, listens for the users who answer,
// and answers the searches of others from an index of shared files (ADR-0002).
//
// It imports only the standard library and two packages of its own: proto, the protocol, and share, the index of shared files. The types of
// this package are aliases of the types in github.com/pomentum/zito/src, where the methods are documented: Session, Pacer, Searches and
// Sharing have theirs there.
//
//	s, err := zito.Open(ctx, zito.Config{Username: "demo", Password: "..."})
//	if err != nil { ... }               // an ErrLogin says why the server refused
//	defer s.Close()
//	answers, err := s.Search(ctx, "some words", token)
//	for r := range answers { ... }      // each is one user's files that match
//
// A search is paid for by the network, and Soulseek publishes no limit: an account that searches too often is refused. Pacer spaces searches,
// Searches keeps what a search found and runs the same words once, and Query writes words as the network reads them. A program that
// searches for a person uses them, and the numbers they take are chosen by the program.
//
// Keep opens a session again when one ends, after a growing wait. A session pings the server on its own.
//
// A client with a Sharing answers the searches of others from its index, and one without says it shares nothing. The client opens a port
// for peers only when Config.Listen is set, and a client that only searches needs none. A client with a Sharing also gives the files of its
// index to the peers that ask, a few at a time (Sharing.UploadSlots), and no other file; Session.Download fetches a file from a user.
package zito

//go:generate go run ./src/internal/forwards
