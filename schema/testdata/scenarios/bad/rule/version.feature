Feature: The version
  Rule: the version is public
    @api @S01
    Scenario: The API answers
      When I call "getVersion"
