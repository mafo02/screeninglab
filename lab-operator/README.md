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

Run the local laboratory from the repository root with `./lab.sh up`, then submit with `./lab.sh run handcrafted`. The CLI uses the Lab Management API and the manager owns preparation, screening, verification, cleanup and result retention. Results are stored under `lab-results/runs/<runId>/run.json` and remain after `./lab.sh down` or a restart. If there is no persistent session, `./lab.sh run handcrafted` retains the isolated, self-cleaning workflow. See the [root laboratory guide](../README.md) for addresses and API examples.
