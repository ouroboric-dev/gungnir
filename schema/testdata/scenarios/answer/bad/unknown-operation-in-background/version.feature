Feature: The version
  Background: the API answers
    Given I call "getStatus" with:
      """
      {"studio": "Example Studio"}
      """

  @api @S01
  Scenario: The API names its version
    When I call "getVersion"
    Then the answer is 200
