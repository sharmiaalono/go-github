# go-github

A small Go client for the GitHub REST API, with the pagination surface that the
list endpoints share: `ListOptions`, `Response`, `addOptions`, and
`parsePagination`.

## Usage

```go
client := github.NewClient(http.DefaultClient) // set client.BaseURL for tests

opts := &github.ListOptions{PerPage: 100}
repos, resp, err := client.Repositories.List(context.Background(), "acme", opts)
```

## Pagination and `ListOptions.PerPage`

`PerPage: 0` is the zero value and means "let GitHub decide": `per_page` is left
out of the request and the server applies its default page size (30 items for
most endpoints). Negative values are treated the same way, because the API
rejects `per_page < 1` with a 422.

Walking pages works with or without an explicit page size. GitHub's `Link`
header carries the effective `per_page` on every relation, but the helpers only
look at the `page` parameter, so a request that never sent `per_page` still gets
correct page numbers back:

```go
page := 0 // 0 is the zero value: the first page
for {
    repos, resp, err := client.Repositories.List(ctx, "acme", &github.ListOptions{Page: page})
    if err != nil {
        return err
    }
    for _, repo := range repos {
        fmt.Println(repo.GetName())
    }
    if resp.NextPage == 0 {
        break
    }
    page = resp.NextPage
}
```

What the tests pin down:

- `ListOptions{PerPage: 0}` and negative values never emit `per_page`; the server
  default applies, and reusing the same options struct on the next page cannot
  silently switch the page size.
- A `Link` header without `per_page` parses exactly like one that carries it.
- Rebuilding a request from a `Link` URL keeps a single `page` and `per_page`
  value: options override an inherited value instead of appending a second one.
- Custom option structs that embed `ListOptions` behave identically.
