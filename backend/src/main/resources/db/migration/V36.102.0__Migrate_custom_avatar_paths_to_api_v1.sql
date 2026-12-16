-- 1.x stored uploaded avatars as /api/users/{id}/avatar; 2.x serves them only under /api/v1 (#716).
UPDATE users u
SET avatar = '/api/v1/users/' || u.id || '/avatar'
WHERE u.avatar = '/api/users/' || u.id || '/avatar'
  AND EXISTS (SELECT 1 FROM user_avatars a WHERE a.user_id = u.id);
