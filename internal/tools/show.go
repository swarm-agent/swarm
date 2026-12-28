package tools

import "context"

// Trial gives every agent on a task one tool more, to try the way of a picture. Only the stand-in of the benchmarks
// uses it: see daemon in cmd/swarm/main.go.
func Trial() {
	Task = append(Task[:len(Task):len(Task)], show)
	Lands = append(Task[:len(Task):len(Task)], notDone)
}

var show = Shows("show", "Shows PNG files as pictures.",
	`{"type":"object","properties":{"paths":{"type":"array","items":{"type":"string"}}},"required":["paths"],"additionalProperties":false}`,
	func(ctx context.Context, at Place, in struct{ Paths []string }) (a Answer, err error) {
		for _, path := range in.Paths {
			png, err := at.Read(ctx, path)
			if err != nil {
				return a, err
			}
			a.Text += path + "\n"
			a.Pictures = append(a.Pictures, []byte(png))
		}
		return a, nil
	})
