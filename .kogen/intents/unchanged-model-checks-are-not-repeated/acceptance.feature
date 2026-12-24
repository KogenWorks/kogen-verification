Feature: Unchanged model checks are not repeated within one Build
  This feature runs verification passes over a fixture project whose stand-in Quint records
  every start. Alpha and beta are its maintained models. Alpha imports a file that imports
  another one. A build column value stands for one Build and its run folder.

  Scenario: A Build checks each model once and a new Build starts afresh
    Given unchanged-model-checks-are-not-repeated: a fixture project with two maintained models and a stand-in Quint
    And unchanged-model-checks-are-not-repeated: the fixture project also has an Intent model
    When unchanged-model-checks-are-not-repeated: these verification passes run:
      | build  | pass | change before the pass |
      | first  | 41   | none                   |
      | first  | 57   | program source         |
      | first  | 63   | none                   |
      | second | 71   | none                   |
      | second | 72   | intent model file      |
    Then unchanged-model-checks-are-not-repeated: the passes show:
      | pass | Quint starts for    | passed              | failed | reused from                  |
      | 41   | intent, alpha, beta | intent, alpha, beta |        |                              |
      | 57   |                     | intent, alpha, beta |        | intent 41, alpha 41, beta 41 |
      | 63   |                     | intent, alpha, beta |        | intent 41, alpha 41, beta 41 |
      | 71   | intent, alpha, beta | intent, alpha, beta |        |                              |
      | 72   | intent              | intent, alpha, beta |        | alpha 71, beta 71            |

  Scenario: Only the model whose deciding inputs changed is checked again
    Given unchanged-model-checks-are-not-repeated: a fixture project with two maintained models and a stand-in Quint
    When unchanged-model-checks-are-not-repeated: these verification passes run:
      | build | pass | change before the pass               |
      | first | 1    | none                                 |
      | first | 2    | alpha model file                     |
      | first | 3    | a file alpha imports                 |
      | first | 4    | a file alpha imports through another |
      | first | 5    | alpha invariants                     |
      | first | 6    | alpha seed                           |
      | first | 7    | alpha samples                        |
      | first | 8    | alpha steps                          |
      | first | 9    | beta model file                      |
      | first | 10   | alpha imports an absent file         |
      | first | 11   | none                                 |
    Then unchanged-model-checks-are-not-repeated: the passes show:
      | pass | Quint starts for | passed      | failed | reused from |
      | 1    | alpha, beta      | alpha, beta |        |             |
      | 2    | alpha            | alpha, beta |        | beta 1      |
      | 3    | alpha            | alpha, beta |        | beta 1      |
      | 4    | alpha            | alpha, beta |        | beta 1      |
      | 5    | alpha            | alpha, beta |        | beta 1      |
      | 6    | alpha            | alpha, beta |        | beta 1      |
      | 7    | alpha            | alpha, beta |        | beta 1      |
      | 8    | alpha            | alpha, beta |        | beta 1      |
      | 9    | beta             | alpha, beta |        | alpha 8     |
      | 10   | alpha            | alpha, beta |        | beta 9      |
      | 11   | alpha            | alpha, beta |        | beta 9      |

  Scenario: A changed Quint tool or Node checks both models again
    Given unchanged-model-checks-are-not-repeated: a fixture project with two maintained models and a stand-in Quint
    When unchanged-model-checks-are-not-repeated: these verification passes run:
      | build | pass | change before the pass            |
      | first | 1    | none                              |
      | first | 2    | the Quint entry script            |
      | first | 3    | another file of the Quint package |
      | first | 4    | a package Quint depends on        |
      | first | 5    | the Node program                  |
      | first | 6    | none                              |
    Then unchanged-model-checks-are-not-repeated: the passes show:
      | pass | Quint starts for | passed      | failed | reused from     |
      | 1    | alpha, beta      | alpha, beta |        |                 |
      | 2    | alpha, beta      | alpha, beta |        |                 |
      | 3    | alpha, beta      | alpha, beta |        |                 |
      | 4    | alpha, beta      | alpha, beta |        |                 |
      | 5    | alpha, beta      | alpha, beta |        |                 |
      | 6    |                  | alpha, beta |        | alpha 5, beta 5 |

  Scenario: A failed or interrupted model check is never reused
    Given unchanged-model-checks-are-not-repeated: a fixture project with two maintained models and a stand-in Quint
    When unchanged-model-checks-are-not-repeated: these verification passes run:
      | build | pass | change before the pass                   |
      | first | 1    | beta fails                               |
      | first | 2    | beta stops failing                       |
      | first | 3    | beta model file, interrupted during beta |
      | first | 4    | none                                     |
    Then unchanged-model-checks-are-not-repeated: the passes show:
      | pass | Quint starts for | passed      | failed | reused from |
      | 1    | alpha, beta      | alpha       | beta   |             |
      | 2    | beta             | alpha, beta |        | alpha 1     |
      | 3    | beta             | interrupted |        | alpha 1     |
      | 4    | beta             | alpha, beta |        | alpha 1     |
