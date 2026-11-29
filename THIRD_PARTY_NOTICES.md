# Third-Party Notices

This project incorporates and adapts concepts, constants, and selected reference
implementations from third-party open-source projects as detailed below.

---

## bwmarrin/discordgo

Selected permission bit constants, permission hierarchy rules, and Discord API
numeric error code constants in `bitfield`, `permissions`, and `types` are
adapted from `github.com/bwmarrin/discordgo`, governed by the BSD 3-Clause
License:

```text
Copyright (c) 2015, Bruce Marriner
All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are met:

* Redistributions of source code must retain the above copyright notice, this
  list of conditions and the following disclaimer.

* Redistributions in binary form must reproduce the above copyright notice,
  this list of conditions and the following disclaimer in the documentation
  and/or other materials provided with the distribution.

* Neither the name of discordgo nor the names of its
  contributors may be used to endorse or promote products derived from
  this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS "AS IS"
AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT LIMITED TO, THE
IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR CONTRIBUTORS BE LIABLE
FOR ANY DIRECT, INDIRECT, INCIDENTAL, SPECIAL, EXEMPLARY, OR CONSEQUENTIAL
DAMAGES (INCLUDING, BUT NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR
SERVICES; LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER
CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY,
OR TORT (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

---

## discordjs/discord.js

Architectural patterns (layered package separation, builder validation rules,
formatter utilities, and tri-state/bitfield ergonomics) are inspired by
`github.com/discordjs/discord.js` (Apache-2.0 License).

---

## disgoorg/disgo

Discord API v10 JSON error code tables (`types/errors.go`) and REST v10 endpoint
parameter/schema conventions (`rest/` and `types/`) reference
`github.com/disgoorg/disgo` (Apache-2.0 License).

---

## diamondburned/arikawa

Modular Go API/state design and rate-limit/gateway patterns were analyzed from
`github.com/diamondburned/arikawa` (ISC License).

---

## petergyang/no-ai-slop

The agent editing skill in `.agents/skills/no-ai-slop/` is adapted from
`github.com/petergyang/no-ai-slop` (MIT License).

---

## Direct Go Dependencies

- `github.com/coder/websocket` — ISC License
- `github.com/klauspost/compress` — BSD 3-Clause / Apache-2.0 / MIT Licenses
