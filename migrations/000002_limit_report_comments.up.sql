ALTER TABLE reports
    ADD CONSTRAINT reports_comment_max_200 CHECK (char_length(comment) <= 200) NOT VALID;
