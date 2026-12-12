// Package share is what a Soulseek client shares: an index of the files a person chose to share, the matching of a search against it, and
// the one way back from a name a peer sends to a file (ADR-0002). Programs import this package: the code is in src/share.
//
// It imports only the standard library. It opens no file and no connection: it holds entries, and says which of them a request names.
// Index is an alias of the type in github.com/pomentum/zito/src/share, where its methods (Set, Search, Resolve, Folder and Counts) are documented.
//
// A peer never names a path of this machine. It names a virtual path, <folder>\<subfolder>\<file>, made here from the folder's name and
// the place of the file under it. Resolve gives a file only for a virtual path that is in the index, by an exact lookup. Nothing a peer
// sends is joined to a folder.
package share
