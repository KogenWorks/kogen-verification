Feature: Readiness, probes, and prerequisites

  Scenario: Readiness accepts accounted assertion red, publishes cache, refuses invalid runs, and invalidates on edits
    Given a verification repository with an Intent whose dry run fails an assertion cleanly
    When Readiness.Check runs
    Then readiness succeeds with Failures true and Cached returns the published record
    When a candidate file, HEAD, baseline file list, or baseline content changes
    Then Readiness.Cached returns nil for every change
    When the dry run instead has an undefined step, a setup failure, or mutates a candidate file
    Then Readiness.Check refuses with intent/not_ready

  Scenario: Feasibility declarations validate structure, execute probes, and bind proof to input bytes
    Given a verification repository with capability and observer feasibility declarations
    When Declarations validates invalid IDs, paths, capability observers, observer paths, and observer exit codes
    Then Declarations refuses them with intent/not_ready
    When Execute runs valid capability and observer declarations
    Then Execute succeeds and appends to the feasibility ndjson log
    And Valid returns true before editing a bound file and false after editing it
    When a check mutates a bound input file, mismatches exit or output, or uses a symlink input
    Then Execute refuses with intent/not_ready

  Scenario: Probe isolates scratch checkout, filters caller secrets, and refuses escaping or symlinked overlays
    Given a verification repository with a secret caller env variable and an internal symlink
    When Probe.Run executes a command writing a file and printing its environment
    Then the source checkout is unchanged, probe sets private HOME and TMPDIR, and the probe environment omits the caller secret
    When Probe.Run receives an escaping path or a symlink target overlay
    Then Probe.Run returns ProbeFileError without running the command

  Scenario: Tool lookup parses configured commands without running them and setup reuses warm state
    Given a verification repository whose configured checks use env assignments, subshells, and a missing program
    When RequireTools checks valid and missing configurations
    Then RequireTools accepts valid commands without executing them and refuses missing programs with environment/tool_missing exit 3 naming the check key
    When Readiness.Setup runs in order with reuse true, after .kogen and source edits, and with reuse false
    Then setup skips unchanged non-.kogen state and reruns after source edits or when reuse is false
    When Readiness.Setup runs a failing setup command
    Then Readiness.Setup refuses with environment/setup_failed exit 3

  Scenario: Step analysis separates JS step files, flags defects and exit wrappers, and keeps unused definitions as warnings
    Given an Intent listing JS step files and a non-JS helper
    When OwnStepFiles and StepItems evaluate missing steps, ambiguous steps, unused definitions, and go run or npx wrappers
    Then OwnStepFiles returns only the JS step files
    And missing steps, ambiguous steps, and unguarded exit wrappers have OK false
    And npx with "--" passthrough has no wrapper defect
    And unused definitions stay OK true with Warning true

  Scenario: Approval attempts retain private redacted evidence and prune past 20 folders safely
    Given a repository with 22 historical attempt folders mixing passed and refused outcomes
    When Attempt.Refuse records a new refused attempt containing a secret and unreached planned step
    Then the retained attempt.json has private permissions, redacts the secret, and lists the unreached step in NotRun
    And pruning leaves 20 attempt folders removing oldest passed attempts first, then oldest refused attempts, and keeping the newest refusal

  Scenario: Prerequisite helper writes missing pinned files safely and respects KOGEN_CUCUMBER
    Given an empty workspace directory and a directory containing an existing custom package.json
    When prereq.WriteMissing runs for cucumber on empty, custom, directory-blocked, and symlink-blocked targets
    Then the empty directory receives pinned package.json and package-lock.json
    And the existing custom package.json is preserved unchanged
    And both non-regular targets return an error
    When KOGEN_CUCUMBER points to a directory with @cucumber/cucumber/bin/cucumber.js
    Then prereq.Cucumber returns KOGEN_CUCUMBER directly
