Feature: Sign up

  Background: a photographer already has an account
    Given I call "signUp" with:
      """
      {"email": "ana+{run}@example.com", "password": "a-long-password"}
      """
    Then the answer is 201

  @api @S01
  Scenario: The API refuses an email already in use, and says why
    When I call "signUp" with:
      """
      {"email": "ana+{run}@example.com", "password": "another-password"}
      """
    Then the answer is 409 "email_taken"

  @browser @S02
  Scenario: The sign-up form says the email is in use, and keeps it
    When I open the home page
    And I choose "Sign up"
    And I enter "ana+{run}@example.com" in "Email"
    And I enter "a-long-password" in "Password"
    And I choose "Create an account"
    Then the page says "Email already in use"
    And "Email" still holds "ana+{run}@example.com"
