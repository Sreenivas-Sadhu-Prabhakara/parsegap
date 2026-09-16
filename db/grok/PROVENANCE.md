# Where the pattern files in this directory came from

`ecs-v1/` and `legacy/` are copied, unmodified, from

    https://github.com/logstash-plugins/logstash-patterns-core
    tag v4.3.4, directory patterns/

`LICENSE.txt` and `NOTICE.TXT` are that project's own, copied from the same tag.
The library is licensed under the Apache License, Version 2.0; the NOTICE file
reads, in full:

    Elasticsearch
    Copyright 2012-2015 Elasticsearch

    This product includes software developed by The Apache Software
    Foundation (http://www.apache.org/).

Nothing in these files has been edited. `db/seed/reference.sql` is generated
from them by `scripts/gen_reference_seed.py`, and a test in `backend/store`
reads both and fails if a shipped definition is not byte-identical with the line
in the file it was taken from.
