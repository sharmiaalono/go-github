# go-github

The `github` package builds numbered list requests and reads GitHub's
`Link` headers. A zero `PerPage` lets the server choose the initial size
unless the URL already specifies one.

```go
opts := github.ListOptions{Page: 1}
for {
    raw, err := github.AddOptions(baseURL, opts)
    if err != nil {
        return err
    }
    res, err := client.Get(raw)
    if err != nil {
        return err
    }
    err = consumePage(res) // check status and read the records
    res.Body.Close()
    if err != nil {
        return err
    }
    next, ok := github.NewResponse(res).NextOptions(opts)
    if !ok {
        break
    }
    opts = next
}
```

If `rel="next"` specifies a positive `per_page`, `NextOptions` uses it.
Otherwise it keeps the caller's size, falling back to the request URL.
For an endpoint that embeds `ListOptions`, pass the full struct to
`AddOptions` and update only its `ListOptions` field. See
[`TestListIssuesAcrossPages`](github/github_test.go) for a runnable example
using a local HTTP server.
