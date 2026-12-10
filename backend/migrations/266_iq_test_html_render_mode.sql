ALTER TABLE iq_test_prompts
    DROP CONSTRAINT IF EXISTS iq_test_prompts_render_mode_check,
    ADD CONSTRAINT iq_test_prompts_render_mode_check
        CHECK (render_mode IN ('svg', 'html', 'markdown', 'text', 'json'));

INSERT INTO iq_test_prompts (slug, name, description, category, render_mode, user_prompt, is_builtin, allow_public, sort_order)
VALUES ('pelican_bicycle_html', 'Animated pelican riding a bicycle', 'Self-contained HTML and SVG animation.', 'svg', 'html',
    'Return one complete, self-contained HTML document showing a pelican riding a bicycle. Animate the spinning wheels and pedaling legs with inline SVG SMIL or CSS keyframes. Include a responsive viewBox and use no scripts or external resources.', TRUE, TRUE, 11)
ON CONFLICT (slug) DO NOTHING;
