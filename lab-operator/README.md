# Lab Operator CLI

`lab` is a thin command-line client of the Lab Management API. It displays configured Jobs, submits a Job identity and formats the returned Run Result; it does not resolve fixtures, coordinate preparation, execute screening or compare outcomes.

Commands:

```sh
lab jobs
lab run handcrafted --version 1
lab show <run-id>
lab show <run-id> --json
```

Set `SCREENINGLAB_MANAGER_URL` or pass `--manager-url` to select the manager. A failed experiment is printed with its retained diagnostic and returns a nonzero exit status.

Run the complete local laboratory from the repository root using `./lab.sh run handcrafted`. The launcher starts isolated loopback services, publishes the handcrafted Control Set through the repository API, invokes this CLI and retains results under `lab-results/runs/<runId>/run.json`. No container runtime or manually started service is needed.
