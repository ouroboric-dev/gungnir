Feature: The version
  @api @S01
  Scenario: The API answers
    When I call "getVersion" with:
    Then the answer is 200
