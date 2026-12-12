# Vocabulary

zito's own terms, one list for people, agents and the lint ([writing.md](writing.md)). Use these words in these meanings, and do
not import another product's (rules.md, Privacy and provenance).

To add or change a term, change this table in the same commit as the text that needs it. Keep one meaning a word and one word a
meaning.

| Term | Meaning |
|---|---|
| Record | A file with an id and front matter: a decision (`ADR`), a feature (`FEAT`), a defect (`BUG`), a report (`RES`) or a trial (`TST`). |
| Owner | The human who signs off: approves a push, a merge, a release, an ADR and a rewording. |
| Session | One login to the Soulseek server, opened with `zito.Open`, that searches, listens and answers until it ends. |
| Search | Words sent to the server, which carries them to the users who may have the files. Not a lookup in the index. |
| Answer | What a user sends back to a search: the files of theirs that match. |
| Index | The list of files a client shares, in `share`, by virtual path. |
| Virtual path | The name a peer sees for a shared file: the folder's name and the place under it, never a path of the machine. |
| Peer | Another user's client that connects to this one. |
| Parent | A user in the distributed network who passes searches down to this client. |
| Pacer | What makes a search wait for its turn, so that the network is not asked too often. |
