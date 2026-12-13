# Commands

Command reference for `canvas-cli`.

For authentication, users should use one of the following methods (the `--token` flag is not supported to avoid tokens in shell history):

```bash
canvas auth login --base-url URL --token-stdin
canvas auth login --base-url URL --token-env CANVAS_TOKEN
```

## Foundation

### version
```bash
canvas version
```

### doctor
```bash
canvas doctor
canvas doctor --json
canvas doctor --timeout 5s
```

### completion
```bash
canvas completion bash
canvas completion zsh
canvas completion fish
canvas completion powershell
```

### auth
```bash
canvas auth status
canvas auth status --json
canvas auth test
canvas auth test --json
canvas auth login --base-url https://school.instructure.com --token-stdin
canvas auth login --base-url https://school.instructure.com --token-env CANVAS_TOKEN
canvas auth logout
canvas auth profiles
canvas auth profiles --json
canvas auth use PROFILE
canvas auth oauth login --login-timeout 5m
canvas auth oauth login --profile school --json
canvas auth refresh --json
```

OAuth login reads the selected profile's `oauth.client_id`, optional
`oauth.client_secret` (both accept `env:NAME`) and registered
`oauth.redirect_uri`. Open the authorization URL printed to stderr; the command
serves the loopback callback, checks state and exchanges S256 PKCE credentials.
It stores tokens in the 0600 config file. Secretless login requires a public-client
Developer Key. `--login-timeout` is positive and defaults to `5m`.
`auth refresh` saves any rotated refresh token. OAuth API calls refresh on 401
at most once per command and retry replayable requests once. `auth status`
reports presence and expiry only. See [authentication](docs/auth.md).

### me
```bash
canvas me get
canvas me get --json

canvas me activity
canvas me todo
canvas me upcoming
```

### api
```bash
canvas api get /api/v1/courses
canvas api get /api/v1/courses/123/assignments --paginate --json
canvas api get /api/v1/courses --query "include[]=term" --raw
canvas api get /api/v1/courses --paginate --limit 50 --page-size 25

canvas api post /api/v1/... --data @payload.json --dry-run
canvas api put /api/v1/... --data @payload.json --dry-run
canvas api delete /api/v1/... --confirm
```

## Student read

### courses
```bash
canvas courses list
canvas courses list --json
canvas courses list --enrollment-state active
canvas courses list --enrollment-type student
canvas courses list --state available
canvas courses list --search "Computer Science"
canvas courses get 123
canvas courses get 123 --json
canvas courses tabs --course 123
canvas courses tabs --course 123 --json
canvas courses export-context --course 123 --out context.json
canvas courses export-context --course 123 --json
canvas courses export-context --course 123 --include "course,assignments,modules"
canvas courses export-context --course 123 --since "2026-01-01T00:00:00Z"
canvas courses export-context --course 123 --concurrency 8
```

### modules
```bash
canvas modules list --course 123
canvas modules list --course 123 --json
canvas modules get --course 123 456
canvas modules get --course 123 456 --json
canvas modules items --course 123 --module 456
canvas modules items --course 123 --module 456 --json
```

### modules item
```bash
canvas modules item --course 123 --module 456 789
```

### modules publish/unpublish
```bash
canvas modules publish --course 123 456 --dry-run
canvas modules publish --course 123 456 --confirm
canvas modules unpublish --course 123 456 --dry-run
canvas modules unpublish --course 123 456 --confirm
```

### assignments
```bash
canvas assignments list --course 123
canvas assignments list --course 123 --json
canvas assignments list --course 123 --bucket unsubmitted
canvas assignments list --course 123 --bucket upcoming --sort due_at --order asc
canvas assignments list --course 123 --due-before "2026-07-01T00:00:00Z"
canvas assignments list --course 123 --include-submission
canvas assignments get --course 123 456
canvas assignments get --course 123 456 --json
canvas assignments groups --course 123
canvas assignments groups --course 123 --json
```

### assignments submit
```bash
canvas assignments submit --course 123 456 --text "My answer"
canvas assignments submit --course 123 456 --url "https://example.com/homework"
canvas assignments submit --course 123 456 --file paper.pdf --dry-run
canvas assignments submit --course 123 456 --file paper.pdf --confirm
canvas assignments submit --course 123 456 --file paper.pdf --confirm --json
```

### assignments update
```bash
canvas assignments update --course 123 456 --due-at "2026-07-15T23:59:00Z" --dry-run
canvas assignments update --course 123 456 --due-at "2026-07-15T23:59:00Z" --confirm
```

### announcements
```bash
canvas announcements list --course 123
canvas announcements list --course 123 --json
canvas announcements create --course 123 --title "Midterm Review" --body-file review.md --dry-run
canvas announcements create --course 123 --title "Midterm Review" --body-file review.md --confirm
```

### announcements get
```bash
canvas announcements get 456
```

### discussions
```bash
canvas discussions list --course 123
canvas discussions list --course 123 --json
canvas discussions get --course 123 456
canvas discussions get --course 123 456 --json
canvas discussions entries --course 123 456
canvas discussions entries --course 123 456 --json
canvas discussions reply --course 123 --did 456 --message "Great point!" --dry-run
canvas discussions reply --course 123 --did 456 --message "Great point!" --confirm
canvas discussions reply-entry --course 123 --did 456 --entry 789 --message "I agree" --dry-run
canvas discussions reply-entry --course 123 --did 456 --entry 789 --message "I agree" --confirm
```

### discussions create
```bash
canvas discussions create --course 123 --title "Week 1 Discussion" --body-file prompt.md --dry-run
```

### files
```bash
canvas files list --course 123
canvas files list --course 123 --json
canvas files download 789 --out syllabus.pdf
canvas files download 789 --out syllabus.pdf --no-overwrite
```

### files get
```bash
canvas files get 789
```

### files download-course
```bash
canvas files download-course --course 123 --out ./course-files
```

### files upload
```bash
canvas files upload --course 123 --file notes.pdf --folder 456 --dry-run
```

### pages
```bash
canvas pages list --course 123
canvas pages list --course 123 --json
canvas pages get --course 123 syllabus
canvas pages get --course 123 syllabus --json
canvas pages update --course 123 syllabus --body-file new-body.md --dry-run
canvas pages update --course 123 syllabus --body-file new-body.md --confirm
```

### submissions
```bash
canvas submissions get --course 123 --assignment 456 --user 789
canvas submissions get --course 123 --assignment 456 --user self --json
canvas submissions list --course 123 --assignment 456
canvas submissions list --course 123 --assignment 456 --json
canvas submissions download --course 123 --assignment 456 --out ./submissions
canvas submissions download --course 123 --assignment 456 --out ./submissions --no-overwrite --json
```

### submissions comment
```bash
canvas submissions comment --course 123 --assignment 456 --user 789 --comment "Good work!" --dry-run
```

## Student actions

### inbox
```bash
canvas inbox list
canvas inbox list --json
canvas inbox get 123
canvas inbox get 123 --json
canvas inbox send --to 456 --subject "Question" --body "When is the exam?" --dry-run
canvas inbox send --to 456 --subject "Question" --body "When is the exam?" --confirm
canvas inbox reply 123 --body "Thanks for the info!" --dry-run
canvas inbox reply 123 --body "Thanks for the info!" --confirm
canvas inbox archive 123 --dry-run
canvas inbox archive 123 --confirm
```

## Teaching team read

### enrollments
```bash
canvas enrollments list --course 123
canvas enrollments list --course 123 --json
```

### sections
```bash
canvas sections list --course 123
canvas sections list --course 123 --json
```

### users
```bash
canvas users list --course 123
canvas users list --course 123 --json
canvas users list --course 123 --enrollment-type teacher
```

### rubrics
```bash
canvas rubrics list --course 123
canvas rubrics list --course 123 --json
```

## Teaching team actions

### grade set
```bash
canvas grade set --course 123 --assignment 456 --user 789 --score 95 --dry-run
canvas grade set --course 123 --assignment 456 --user 789 --score 95 --confirm
canvas grade set --course 123 --assignment 456 --user 789 --score 95 --confirm --json
```

### grade comment
```bash
canvas grade comment --course 123 --assignment 456 --user 789 --comment "Excellent analysis" --dry-run
canvas grade comment --course 123 --assignment 456 --user 789 --comment "Excellent analysis" --confirm
```

### grade import
```bash
canvas grade import --course 123 --assignment 456 --csv grades.csv --dry-run
canvas grade import --course 123 --assignment 456 --csv grades.csv --confirm
canvas grade import --course 123 --assignment 456 --csv grades.csv --confirm --json
canvas grade import --course 123 --assignment 456 --csv grades.csv --confirm --continue-on-error
```

### grade rubric
```bash
canvas grade rubric --course 123 --assignment 456 --user 789 --rubric-json rubric.json --dry-run
canvas grade rubric --course 123 --assignment 456 --user 789 --rubric-json rubric.json --confirm
```
