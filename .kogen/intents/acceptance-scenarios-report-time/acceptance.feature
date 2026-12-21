Feature: Report per-scenario acceptance timings and timeout limits in verification logs

  This feature checks that acceptance command_result events report scenarios_ms in report order and timeout pass_aborted events report limit_ms and item_wall_ms without altering Pass JSON or non-timeout pass events.

  Scenario: Report per-scenario timings in acceptance command_result
    When acceptance-scenarios-report-time: the timing driver runs the "timed-pass" case
    Then acceptance-scenarios-report-time: the acceptance command_result has scenarios_ms:
      """
      [
        {"name": "Add item", "status": "passed", "ms": 2100},
        {"name": "Remove item", "status": "passed", "ms": 400},
        {"name": "Empty cart", "status": "passed", "ms": 9800}
      ]
      """
    And acceptance-scenarios-report-time: the Pass JSON contains none of scenarios_ms, limit_ms or item_wall_ms

  Scenario: Report failed scenario and scenario outline examples in scenarios_ms
    When acceptance-scenarios-report-time: the timing driver runs the "failed-and-outline" case
    Then acceptance-scenarios-report-time: the acceptance command_result has scenarios_ms:
      """
      [
        {"name": "Apply coupon", "status": "failed", "ms": 1250},
        {"name": "Checkout as guest", "status": "passed", "ms": 300},
        {"name": "Checkout as member", "status": "passed", "ms": 650}
      ]
      """

  Scenario: Report null ms when a scenario has no finish or no instants
    When acceptance-scenarios-report-time: the timing driver runs the "unfinished-and-untimed" case
    Then acceptance-scenarios-report-time: the acceptance command_result has scenarios_ms:
      """
      [
        {"name": "First done", "status": "passed", "ms": 500},
        {"name": "No instants", "status": "passed", "ms": null},
        {"name": "Never finishes", "status": "report_invalid", "ms": null}
      ]
      """

  Scenario: Report limit_ms and item_wall_ms on a timeout pass_aborted event
    When acceptance-scenarios-report-time: the timing driver runs the "timeout" case
    Then acceptance-scenarios-report-time: the pass_aborted event has cause "timeout", limit_ms 1000 and item_wall_ms at least 1000

  Scenario: Omit limit_ms and item_wall_ms from a pass event without timeout
    When acceptance-scenarios-report-time: the timing driver runs the "no-timeout" case
    Then acceptance-scenarios-report-time: the acceptance command_result has scenarios_ms:
      """
      [
        {"name": "Add item", "status": "passed", "ms": 100}
      ]
      """
    And acceptance-scenarios-report-time: the pass event has neither limit_ms nor item_wall_ms
