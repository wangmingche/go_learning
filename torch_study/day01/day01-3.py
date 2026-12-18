import time

import functools

"""
1 装饰起什么？作用

    装饰器是语法糖，接受函数对象，返回包装后的先函数；在不修改原函数代码前提下对函数做增强；
    计时，日志，重试，权限，异常捕获

2. functools.wraps 的作用？不加会出现什么？
复制原函数元信息（__name__,__doc__）;不加，被装饰函数名字会变成内部 wrapper，调试，反射，文档错乱

3. 带参数装饰器为什么嵌套三层？

第一层接受装饰器配置参数，第二层接受装饰函数，第三层 wrapper 真正执行逻辑，@retry(max_times=3)等价于retry(3)(func)

4. *args,**kwargs 作用？
    *args接受任意位置参数元组；**kwargs 接受任意关键字参数字典，保证装饰器可以兼容任意签名的被装饰函数
    
"""
def timer(func):
    @functools.wraps(func)
    def wrapper(*args,**kwargs):
        start = time.perf_counter()
        res=func(*args,**kwargs)
        cost = time.perf_counter() - start
        print(f"[{func.__name__}] cost{cost:.4f}s")
        return res
    return wrapper

@timer
def heavy_work():
    time.sleep(0.5)

heavy_work()