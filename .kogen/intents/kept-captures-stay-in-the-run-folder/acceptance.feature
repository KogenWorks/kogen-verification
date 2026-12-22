Feature: Kept captures stay in the run folder
  This feature runs Verify on a fixture checkout, mostly with a run folder inside that checkout, as a Build does, and checks where the kept screen captures are afterwards.

  Scenario: The kept copy is in the run folder
    When kept-captures-stay-in-the-run-folder: Verify runs with the run folder ".kogen/local/runs/r1" inside the checkout and an acceptance command that writes "home.png" into KOGEN_CAPTURE_DIR
    Then kept-captures-stay-in-the-run-folder: the pass is green
    And kept-captures-stay-in-the-run-folder: the recorded path of "home.png" is inside the run folder and the file there has the bytes the command wrote
    And kept-captures-stay-in-the-run-folder: KOGEN_CAPTURE_DIR was an empty folder outside the checkout and the scratch copy and is gone after the run

  Scenario: The system temp folder holds no kept copy
    When kept-captures-stay-in-the-run-folder: Verify runs with the run folder ".kogen/local/runs/r1" inside the checkout and an acceptance command that writes "home.png" into KOGEN_CAPTURE_DIR
    Then kept-captures-stay-in-the-run-folder: the system temp folder holds no entry whose name starts with "captures-"
    When kept-captures-stay-in-the-run-folder: Verify runs without a run folder and an acceptance command that writes "home.png" into KOGEN_CAPTURE_DIR
    Then kept-captures-stay-in-the-run-folder: the recorded file of "home.png" is gone and no copy of it is left in the system temp folder

  Scenario: A run stopped at the acceptance time limit keeps its copy in the run folder
    When kept-captures-stay-in-the-run-folder: Verify runs with the run folder ".kogen/local/runs/r1" inside the checkout and an acceptance command that writes "home.png" into KOGEN_CAPTURE_DIR and then runs into the acceptance time limit
    Then kept-captures-stay-in-the-run-folder: the acceptance run timed out
    And kept-captures-stay-in-the-run-folder: the recorded path of "home.png" is inside the run folder and the file there has the bytes the command wrote

  Scenario: Two passes on two trees keep two files in the run folder
    When kept-captures-stay-in-the-run-folder: Verify runs twice on two different trees with the run folder ".kogen/local/runs/r1" inside the checkout and an acceptance command that writes a different "home.png" each time
    Then kept-captures-stay-in-the-run-folder: each record names its own "home.png" inside the run folder with the bytes of its own pass and its own tree
