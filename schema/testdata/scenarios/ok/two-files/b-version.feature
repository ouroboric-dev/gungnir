Feature: The version, again

  @S02 @api
  Scenario: The API answers with its version
    When I call 'getVersion'
    Then the answer is 200
    And I keep "version" as "v"
