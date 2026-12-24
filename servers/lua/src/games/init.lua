-- Public file of the games module. It holds the rules of each scenario.
return {
  new_echo = require("games.echo").new,
  new_room = require("games.room").new,
  new_fighting = require("games.fighting").new,
}
