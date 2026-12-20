# go-github

A small Go client helper for GitHub API pagination.

## Pagination

When `ListOptions.PerPage` is 0, `per_page` is omitted from the request and
the GitHub API applies its default page size (30), reporting the effective
size in the response `Link` header. `Response.PerPage` captures that
server-established size so it can be carried into subsequent requests:

```go
opts := ListOptions{Page: 1} // PerPage 0: use the API default.
resp := NewResponse(httpResp)

fmt.Println("effective page size:", resp.PerPage)

if next, ok := resp.NextListOptions(); ok {
    // next.PerPage matches the size the server actually used,
    // so page sizes stay consistent across requests.
    _ = next.Query().Encode() // e.g. "page=2&per_page=30"
}
```
